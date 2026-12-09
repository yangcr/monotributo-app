package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"monotributo/internal/arca"
	"monotributo/internal/pdfqr"
	"monotributo/internal/store"
)

// ImportFile is one uploaded invoice PDF.
type ImportFile struct {
	Name string
	Data []byte
}

// ImportItem is the outcome for one file.
type ImportItem struct {
	File      string `json:"file"`
	Status    string `json:"status"` // imported | duplicate | error
	Message   string `json:"message,omitempty"`
	InvoiceID int64  `json:"invoiceId,omitempty"`
	Label     string `json:"label,omitempty"` // e.g. "Factura E 00002-00000017"
}

// ImportResult summarizes an import.
type ImportResult struct {
	Imported   int          `json:"imported"`
	Duplicates int          `json:"duplicates"`
	Errors     int          `json:"errors"`
	Items      []ImportItem `json:"items"`
}

var importKinds = map[int]string{
	arca.CbteFacturaC: "C", arca.CbteNotaCreditoC: "C",
	arca.CbteFacturaE: "E", arca.CbteNotaCreditoE: "E",
}

// ImportPDFs reads the ARCA QR of each invoice PDF and stores the vouchers
// that are not in the database yet. This covers vouchers the web services
// cannot query, such as those issued from "Comprobantes en línea" or from a
// point of sale managed by another system. It does not call ARCA except to
// resolve country names from cached parameters.
func (s *Service) ImportPDFs(ctx context.Context, files []ImportFile) (*ImportResult, error) {
	res := &ImportResult{Items: []ImportItem{}}
	add := func(it ImportItem) {
		switch it.Status {
		case "imported":
			res.Imported++
		case "duplicate":
			res.Duplicates++
		default:
			res.Errors++
		}
		res.Items = append(res.Items, it)
	}
	for _, f := range files {
		it := ImportItem{File: f.Name}
		inv, err := s.invoiceFromPDF(ctx, f.Data)
		if err != nil {
			it.Status, it.Message = "error", err.Error()
			add(it)
			continue
		}
		it.Label = fmt.Sprintf("%s %05d-%08d", cbteName(inv.CbteTipo), inv.PtoVta, inv.Nro)
		if old, err := s.Store.FindInvoice(ctx, inv.CbteTipo, inv.PtoVta, inv.Nro); err == nil {
			it.Status, it.InvoiceID, it.Message = "duplicate", old.ID, "ya estaba cargada"
			add(it)
			continue
		}
		id, err := s.Store.InsertInvoice(ctx, inv)
		if err != nil {
			return nil, err
		}
		it.Status, it.InvoiceID = "imported", id
		add(it)
	}
	return res, nil
}

func (s *Service) invoiceFromPDF(ctx context.Context, pdf []byte) (*store.Invoice, error) {
	d, err := pdfqr.FromPDF(pdf)
	if err != nil {
		return nil, err
	}
	if d.CUIT != s.CUIT {
		return nil, fmt.Errorf("el comprobante es de la CUIT %d, no de %d", d.CUIT, s.CUIT)
	}
	kind, ok := importKinds[d.TipoCmp]
	if !ok {
		return nil, fmt.Errorf("tipo de comprobante %d no soportado (sólo Factura y Nota de Crédito C o E)", d.TipoCmp)
	}
	if _, err := parseDate(d.Fecha); err != nil {
		return nil, fmt.Errorf("fecha inválida en el QR: %q", d.Fecha)
	}
	if d.TipoCodAut != "" && d.TipoCodAut != "E" {
		return nil, fmt.Errorf("el comprobante no fue autorizado con CAE (tipo %q)", d.TipoCodAut)
	}
	inv := &store.Invoice{
		Source: "pdf", Kind: kind, CbteTipo: d.TipoCmp, PtoVta: d.PtoVta, Nro: d.NroCmp, Fecha: d.Fecha,
		Moneda: d.Moneda, Cotizacion: d.Ctz, Total: d.Importe, CAE: strconv.FormatInt(d.CodAut, 10),
	}
	if inv.Moneda == "" {
		inv.Moneda = "PES"
	}
	if inv.Cotizacion == 0 {
		inv.Cotizacion = 1
	}
	if d.CodAut == 0 {
		inv.CAE = ""
	}

	// The QR has no client name, country or description: take them from the
	// latest invoice to the same receptor, if any.
	if kind == "E" {
		inv.CuitPais = d.NroDocRec
		inv.Concepto = arca.ExpoServicios
	} else {
		inv.DocTipo, inv.DocNro = d.TipoDocRec, d.NroDocRec
		if inv.DocTipo == 0 {
			inv.DocTipo = arca.DocConsumidorFinal
		}
	}
	if ref, err := s.Store.LatestForReceptor(ctx, kind, d.NroDocRec); err == nil && d.NroDocRec != 0 {
		inv.Cliente, inv.Domicilio, inv.Descripcion = ref.Cliente, ref.Domicilio, ref.Descripcion
		inv.PaisDst, inv.PaisDesc, inv.IDImpositivo, inv.Idioma = ref.PaisDst, ref.PaisDesc, ref.IDImpositivo, ref.Idioma
		inv.CondIVA = ref.CondIVA
		if ref.Concepto != 0 {
			inv.Concepto = ref.Concepto
		}
	} else if kind == "E" && d.NroDocRec != 0 {
		inv.PaisDesc = s.countryForCUIT(ctx, d.NroDocRec)
	}
	return inv, nil
}

// countryForCUIT names the country of a generic foreign CUIT ("CUIT país")
// from ARCA's cached list, e.g. "ESTADOS UNIDOS - Persona Jurídica" → "ESTADOS UNIDOS".
func (s *Service) countryForCUIT(ctx context.Context, cuit int64) string {
	ps, err := s.CountryCUITs(ctx)
	if err != nil {
		return ""
	}
	id := strconv.FormatInt(cuit, 10)
	for _, p := range ps {
		if p.ID == id {
			if i := strings.LastIndex(p.Desc, " - "); i > 0 {
				return strings.TrimSpace(p.Desc[:i])
			}
			return p.Desc
		}
	}
	return ""
}

func cbteName(tipo int) string {
	switch tipo {
	case arca.CbteFacturaC:
		return "Factura C"
	case arca.CbteNotaCreditoC:
		return "Nota de Crédito C"
	case arca.CbteFacturaE:
		return "Factura E"
	case arca.CbteNotaCreditoE:
		return "Nota de Crédito E"
	}
	return fmt.Sprintf("Comprobante %d", tipo)
}
