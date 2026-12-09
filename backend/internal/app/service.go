// Package app holds the business logic between the HTTP API, ARCA and the store.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"monotributo/internal/arca"
	"monotributo/internal/store"
)

// Service is the application core.
type Service struct {
	ARCA  arca.Client
	Store *store.Store
	CUIT  int64
	Log   *slog.Logger

	emitMu sync.Mutex

	// TableAutoUpdate: the category table is refreshed from ARCA's public page.
	TableAutoUpdate bool
	tableMu         sync.Mutex
	tableLastErr    string
	tableLastTry    *time.Time

	paramsMu sync.Mutex
	params   map[string]cachedParams
}

type cachedParams struct {
	at   time.Time
	vals []arca.Param
}

// New builds the service.
func New(c arca.Client, s *store.Store, cuit int64, log *slog.Logger) *Service {
	return &Service{ARCA: c, Store: s, CUIT: cuit, Log: log, params: map[string]cachedParams{}}
}

// ValidationError is a user-facing input error.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

func now() time.Time { return time.Now().In(arca.ArgentinaTZ) }

func dateStr(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func parseDate(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", strings.TrimSpace(s), arca.ArgentinaTZ)
}

// ---------------------------------------------------------------- params

func (s *Service) cachedParams(ctx context.Context, key string, fetch func(context.Context) ([]arca.Param, error)) ([]arca.Param, error) {
	s.paramsMu.Lock()
	c, ok := s.params[key]
	s.paramsMu.Unlock()
	if ok && time.Since(c.at) < 24*time.Hour {
		return c.vals, nil
	}
	vals, err := fetch(ctx)
	if err != nil {
		return nil, err
	}
	s.paramsMu.Lock()
	s.params[key] = cachedParams{at: time.Now(), vals: vals}
	s.paramsMu.Unlock()
	return vals, nil
}

// Countries returns the WSFEX destination countries.
func (s *Service) Countries(ctx context.Context) ([]arca.Param, error) {
	return s.cachedParams(ctx, "paises", s.ARCA.FEXCountries)
}

// CountryCUITs returns the generic CUITs per country.
func (s *Service) CountryCUITs(ctx context.Context) ([]arca.Param, error) {
	return s.cachedParams(ctx, "cuits", s.ARCA.FEXCountryCUITs)
}

// CondicionesIVA returns the receptor IVA conditions for class C vouchers.
func (s *Service) CondicionesIVA(ctx context.Context) ([]arca.Param, error) {
	return s.cachedParams(ctx, "condiva", func(ctx context.Context) ([]arca.Param, error) {
		return s.ARCA.FECondicionIvaReceptor(ctx, "C")
	})
}

// Cotizacion returns ARCA's exchange rate for monID ("DOL", "060"...).
func (s *Service) Cotizacion(ctx context.Context, kind, monID string) (float64, error) {
	if monID == "" || monID == "PES" {
		return 1, nil
	}
	if kind == "E" {
		return s.ARCA.FEXCotizacion(ctx, monID)
	}
	return s.ARCA.FECotizacion(ctx, monID)
}

func (s *Service) countryName(ctx context.Context, code int) string {
	ps, err := s.Countries(ctx)
	if err != nil {
		return ""
	}
	id := strconv.Itoa(code)
	for _, p := range ps {
		if p.ID == id {
			return p.Desc
		}
	}
	return ""
}

// ---------------------------------------------------------------- profile

// Profile returns the padrón data, cached for a day unless refresh is set.
func (s *Service) Profile(ctx context.Context, refresh bool) (*arca.Persona, error) {
	cached, err := s.Store.GetPadron(ctx, s.CUIT)
	if err == nil && !refresh && time.Since(cached.FetchedAt) < 24*time.Hour {
		return cached, nil
	}
	p, ferr := s.ARCA.GetPersona(ctx, s.CUIT)
	if ferr != nil {
		if cached != nil {
			s.Log.Warn("padrón no disponible, uso caché", "err", ferr)
			return cached, nil
		}
		return nil, ferr
	}
	if p.CUIT == 0 {
		p.CUIT = s.CUIT
	}
	if err := s.Store.SavePadron(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// ---------------------------------------------------------------- invoices

// NewInvoiceInput is the body of POST /api/invoices.
type NewInvoiceInput struct {
	Kind        string  `json:"kind"` // C | E
	Fecha       string  `json:"fecha"`
	Concepto    int     `json:"concepto"` // C: 1 productos, 2 servicios, 3 ambos. E: tipo expo 1, 2, 4
	Total       float64 `json:"total"`
	Moneda      string  `json:"moneda"`
	Cotizacion  float64 `json:"cotizacion"`
	Descripcion string  `json:"descripcion"`

	// Factura C
	DocTipo   int    `json:"docTipo"`
	DocNro    int64  `json:"docNro"`
	CondIVA   int    `json:"condIva"`
	Receptor  string `json:"receptor"`
	ServDesde string `json:"servDesde"`
	ServHasta string `json:"servHasta"`
	VtoPago   string `json:"vtoPago"`

	// Factura E
	Cliente      string `json:"cliente"`
	Domicilio    string `json:"domicilio"`
	PaisDst      int    `json:"paisDst"`
	CuitPais     int64  `json:"cuitPais"`
	IDImpositivo string `json:"idImpositivo"`
	Idioma       int    `json:"idioma"`
	FechaPago    string `json:"fechaPago"`
	FormaPago    string `json:"formaPago"`
	Incoterms    string `json:"incoterms"`

	ClientID   int64  `json:"clientId"`
	SaveClient string `json:"saveClient"` // name to save the receptor under, if not empty
}

// EmitResult is returned by Emit.
type EmitResult struct {
	Invoice *store.Invoice   `json:"invoice,omitempty"`
	Result  *arca.AuthResult `json:"result"`
}

// ConsumidorFinalLimit is the amount from which a final consumer must be identified.
const ConsumidorFinalLimit = 10_000_000

func round2(v float64) float64 {
	if v < 0 {
		return -round2(-v)
	}
	return float64(int64(v*100+0.5)) / 100
}

// Emit validates input, asks ARCA for a CAE and stores the voucher.
func (s *Service) Emit(ctx context.Context, in NewInvoiceInput) (*EmitResult, error) {
	in.Total = round2(in.Total)
	if in.Total <= 0 {
		return nil, invalid("el monto debe ser mayor a 0")
	}
	fecha, err := parseDate(in.Fecha)
	if err != nil {
		return nil, invalid("fecha del comprobante inválida")
	}
	if in.Moneda == "" {
		in.Moneda = "PES"
	}
	settings, err := s.Store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}

	if in.Moneda != "PES" && in.Cotizacion <= 0 {
		ctz, err := s.Cotizacion(ctx, in.Kind, in.Moneda)
		if err != nil {
			return nil, fmt.Errorf("no se pudo obtener la cotización: %w", err)
		}
		in.Cotizacion = ctz
	}
	if in.Moneda == "PES" {
		in.Cotizacion = 1
	}

	var res *EmitResult
	switch in.Kind {
	case "C":
		res, err = s.emitC(ctx, in, fecha, settings)
	case "E":
		res, err = s.emitE(ctx, in, fecha, settings)
	default:
		return nil, invalid("tipo de factura inválido (C o E)")
	}
	if err != nil || res.Invoice == nil {
		return res, err
	}

	if in.ClientID != 0 {
		_ = s.Store.TouchClient(ctx, in.ClientID)
	}
	if name := strings.TrimSpace(in.SaveClient); name != "" {
		c := clientFromInput(name, in)
		if err := s.Store.SaveClient(ctx, c); err == nil {
			_ = s.Store.TouchClient(ctx, c.ID)
		}
	}
	return res, nil
}

func clientFromInput(name string, in NewInvoiceInput) *store.SavedClient {
	c := &store.SavedClient{Name: name, Moneda: in.Moneda, Descripcion: in.Descripcion, Idioma: in.Idioma}
	if in.Kind == "E" {
		c.Kind = "EXT"
		c.Domicilio, c.PaisDst, c.CuitPais, c.IDImpositivo = in.Domicilio, in.PaisDst, in.CuitPais, in.IDImpositivo
		c.DocTipo = arca.DocConsumidorFinal
	} else {
		c.Kind = "AR"
		c.DocTipo, c.DocNro, c.CondIVA, c.Domicilio = in.DocTipo, in.DocNro, in.CondIVA, in.Domicilio
	}
	return c
}

func (s *Service) emitC(ctx context.Context, in NewInvoiceInput, fecha time.Time, st store.Settings) (*EmitResult, error) {
	if st.PtoVtaC == 0 {
		return nil, invalid("configurá el punto de venta para Factura C en Configuración")
	}
	if in.Concepto < 1 || in.Concepto > 3 {
		return nil, invalid("concepto inválido")
	}
	if in.DocTipo == 0 {
		in.DocTipo = arca.DocConsumidorFinal
	}
	if in.DocTipo == arca.DocConsumidorFinal {
		in.DocNro = 0
		if in.CondIVA == 0 {
			in.CondIVA = 5
		}
		if in.Total*in.Cotizacion >= ConsumidorFinalLimit {
			return nil, invalid("para montos desde $10.000.000 ARCA exige identificar al receptor (CUIT o DNI)")
		}
	} else if in.DocNro <= 0 {
		return nil, invalid("ingresá el número de documento del receptor")
	}
	if in.DocTipo == arca.DocCUIT && !ValidCUIT(in.DocNro) {
		return nil, invalid("el CUIT del receptor no es válido")
	}
	if in.CondIVA == 0 {
		return nil, invalid("elegí la condición frente al IVA del receptor")
	}
	maxBack := 5
	if in.Concepto != arca.ConceptoProductos {
		maxBack = 10
	}
	today := now().Truncate(24 * time.Hour)
	if d := int(today.Sub(fecha).Hours() / 24); d > maxBack {
		return nil, invalid("ARCA permite fechar el comprobante hasta %d días atrás", maxBack)
	}
	var desde, hasta, vto time.Time
	if in.Concepto != arca.ConceptoProductos {
		var e1, e2, e3 error
		desde, e1 = parseDate(in.ServDesde)
		hasta, e2 = parseDate(in.ServHasta)
		vto, e3 = parseDate(in.VtoPago)
		if e1 != nil || e2 != nil || e3 != nil {
			return nil, invalid("completá las fechas del servicio y el vencimiento de pago")
		}
		if hasta.Before(desde) {
			return nil, invalid("la fecha de fin del servicio es anterior a la de inicio")
		}
	}

	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	last, err := s.ARCA.FELastVoucher(ctx, st.PtoVtaC, arca.CbteFacturaC)
	if err != nil {
		return nil, err
	}
	req := arca.FERequest{
		PtoVta: st.PtoVtaC, CbteTipo: arca.CbteFacturaC, Nro: last + 1, Concepto: in.Concepto,
		DocTipo: in.DocTipo, DocNro: in.DocNro, CondIVARecept: in.CondIVA, Fecha: fecha, Total: in.Total,
		ServDesde: desde, ServHasta: hasta, VtoPago: vto, MonID: in.Moneda, MonCotiz: in.Cotizacion,
	}
	r, err := s.ARCA.FEAuthorize(ctx, req)
	if err != nil {
		return nil, err
	}
	if !r.Approved {
		return &EmitResult{Result: r}, nil
	}
	inv := &store.Invoice{
		Source: "app", Kind: "C", CbteTipo: arca.CbteFacturaC, PtoVta: st.PtoVtaC, Nro: req.Nro, Fecha: dateStr(fecha),
		Concepto: in.Concepto, DocTipo: in.DocTipo, DocNro: in.DocNro, CondIVA: in.CondIVA, Cliente: strings.TrimSpace(in.Receptor),
		Domicilio: in.Domicilio, Descripcion: in.Descripcion, Moneda: in.Moneda, Cotizacion: in.Cotizacion, Total: in.Total,
		ServDesde: dateStr(desde), ServHasta: dateStr(hasta), VtoPago: dateStr(vto), CAE: r.CAE, CAEVto: dateStr(r.CAEVto),
		Observaciones: strings.Join(r.Observations, "\n"),
	}
	return s.storeEmitted(ctx, inv, r)
}

func (s *Service) emitE(ctx context.Context, in NewInvoiceInput, fecha time.Time, st store.Settings) (*EmitResult, error) {
	if st.PtoVtaE == 0 {
		return nil, invalid("configurá el punto de venta de exportación en Configuración")
	}
	if in.Concepto != arca.ExpoBienes && in.Concepto != arca.ExpoServicios && in.Concepto != arca.ExpoOtros {
		return nil, invalid("tipo de exportación inválido")
	}
	in.Cliente = strings.TrimSpace(in.Cliente)
	in.Domicilio = strings.TrimSpace(in.Domicilio)
	if in.Cliente == "" || in.Domicilio == "" {
		return nil, invalid("completá el nombre y el domicilio del cliente")
	}
	if in.PaisDst == 0 {
		return nil, invalid("elegí el país de destino")
	}
	if in.CuitPais == 0 && strings.TrimSpace(in.IDImpositivo) == "" {
		return nil, invalid("indicá el CUIT del país o el ID impositivo del cliente")
	}
	if strings.TrimSpace(in.Descripcion) == "" {
		return nil, invalid("completá la descripción")
	}
	var fechaPago time.Time
	if in.Concepto != arca.ExpoBienes {
		var err error
		if fechaPago, err = parseDate(in.FechaPago); err != nil {
			return nil, invalid("para servicios ARCA exige la fecha de pago")
		}
		if fechaPago.Before(fecha) {
			return nil, invalid("la fecha de pago debe ser igual o posterior a la del comprobante")
		}
	}
	if d := now().Truncate(24*time.Hour).Sub(fecha).Hours() / 24; d > 5 || d < -5 {
		return nil, invalid("la fecha del comprobante de exportación debe estar dentro de ±5 días de hoy")
	}

	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	last, err := s.ARCA.FEXLastVoucher(ctx, st.PtoVtaE, arca.CbteFacturaE)
	if err != nil {
		return nil, err
	}
	req := arca.FEXRequest{
		PtoVta: st.PtoVtaE, CbteTipo: arca.CbteFacturaE, Nro: last + 1, Fecha: fecha, TipoExpo: in.Concepto,
		DstPais: in.PaisDst, Cliente: in.Cliente, CuitPaisCliente: in.CuitPais, Domicilio: in.Domicilio,
		IDImpositivo: strings.TrimSpace(in.IDImpositivo), MonID: in.Moneda, MonCotiz: in.Cotizacion, Total: in.Total,
		Descripcion: in.Descripcion, Idioma: in.Idioma, FechaPago: fechaPago, FormaPago: in.FormaPago, Incoterms: in.Incoterms,
	}
	r, err := s.ARCA.FEXAuthorize(ctx, req)
	if err != nil {
		return nil, err
	}
	if !r.Approved {
		return &EmitResult{Result: r}, nil
	}
	inv := &store.Invoice{
		Source: "app", Kind: "E", CbteTipo: arca.CbteFacturaE, PtoVta: st.PtoVtaE, Nro: req.Nro, Fecha: dateStr(fecha),
		Concepto: in.Concepto, DocTipo: 0, Cliente: in.Cliente, Domicilio: in.Domicilio, PaisDst: in.PaisDst,
		PaisDesc: s.countryName(ctx, in.PaisDst), CuitPais: in.CuitPais, IDImpositivo: in.IDImpositivo, Idioma: in.Idioma,
		Descripcion: in.Descripcion, Moneda: in.Moneda, Cotizacion: in.Cotizacion, Total: in.Total, VtoPago: dateStr(fechaPago),
		CAE: r.CAE, CAEVto: dateStr(r.CAEVto), Observaciones: strings.Join(r.Observations, "\n"),
	}
	return s.storeEmitted(ctx, inv, r)
}

func (s *Service) storeEmitted(ctx context.Context, inv *store.Invoice, r *arca.AuthResult) (*EmitResult, error) {
	id, err := s.Store.InsertInvoice(ctx, inv)
	if err != nil {
		// The voucher exists in ARCA: report it loudly so it can be re-synced.
		s.Log.Error("comprobante autorizado pero no guardado", "tipo", inv.CbteTipo, "pto", inv.PtoVta, "nro", inv.Nro, "cae", inv.CAE, "err", err)
		return nil, fmt.Errorf("ARCA autorizó el comprobante %d-%d (CAE %s) pero no se pudo guardar localmente: %w", inv.PtoVta, inv.Nro, inv.CAE, err)
	}
	saved, err := s.Store.GetInvoice(ctx, id)
	if err != nil {
		return nil, err
	}
	return &EmitResult{Invoice: saved, Result: r}, nil
}

// CreditNote issues a Nota de Crédito C/E for the whole amount of an invoice.
func (s *Service) CreditNote(ctx context.Context, invoiceID int64) (*EmitResult, error) {
	orig, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil {
		return nil, err
	}
	if orig.CbteTipo != arca.CbteFacturaC && orig.CbteTipo != arca.CbteFacturaE {
		return nil, invalid("sólo se pueden anular facturas")
	}
	if has, _ := s.Store.HasCreditFor(ctx, orig.ID); has {
		return nil, invalid("esta factura ya tiene una nota de crédito")
	}
	origDate, _ := parseDate(orig.Fecha)
	today := now()
	assoc := []arca.AssociatedVoucher{{Tipo: orig.CbteTipo, PtoVta: orig.PtoVta, Nro: orig.Nro, Cuit: s.CUIT, Fecha: origDate}}

	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	var r *arca.AuthResult
	nc := *orig
	nc.ID, nc.Source, nc.AssocID, nc.Fecha = 0, "app", &orig.ID, dateStr(today)
	switch orig.Kind {
	case "C":
		last, err := s.ARCA.FELastVoucher(ctx, orig.PtoVta, arca.CbteNotaCreditoC)
		if err != nil {
			return nil, err
		}
		req := arca.FERequest{
			PtoVta: orig.PtoVta, CbteTipo: arca.CbteNotaCreditoC, Nro: last + 1, Concepto: orig.Concepto,
			DocTipo: orig.DocTipo, DocNro: orig.DocNro, CondIVARecept: orig.CondIVA, Fecha: today, Total: orig.Total,
			MonID: orig.Moneda, MonCotiz: orig.Cotizacion, Asociados: assoc,
		}
		if req.CondIVARecept == 0 {
			req.CondIVARecept = 5
		}
		if orig.Concepto != arca.ConceptoProductos {
			req.ServDesde, _ = parseDate(orig.ServDesde)
			req.ServHasta, _ = parseDate(orig.ServHasta)
			req.VtoPago = today
			if req.ServDesde.IsZero() {
				req.ServDesde, req.ServHasta = origDate, origDate
			}
			nc.VtoPago = dateStr(today)
		}
		if r, err = s.ARCA.FEAuthorize(ctx, req); err != nil {
			return nil, err
		}
		nc.CbteTipo, nc.Nro = arca.CbteNotaCreditoC, req.Nro
	case "E":
		last, err := s.ARCA.FEXLastVoucher(ctx, orig.PtoVta, arca.CbteNotaCreditoE)
		if err != nil {
			return nil, err
		}
		req := arca.FEXRequest{
			PtoVta: orig.PtoVta, CbteTipo: arca.CbteNotaCreditoE, Nro: last + 1, Fecha: today, TipoExpo: orig.Concepto,
			DstPais: orig.PaisDst, Cliente: orig.Cliente, CuitPaisCliente: orig.CuitPais, Domicilio: orig.Domicilio,
			IDImpositivo: orig.IDImpositivo, MonID: orig.Moneda, MonCotiz: orig.Cotizacion, Total: orig.Total,
			Descripcion: "Anulación " + orig.Descripcion, Idioma: orig.Idioma, Asociados: assoc,
		}
		if req.Cliente == "" || req.Domicilio == "" || req.DstPais == 0 {
			return nil, invalid("faltan datos del cliente en la factura original (importada de ARCA); emití la nota de crédito desde ARCA")
		}
		if r, err = s.ARCA.FEXAuthorize(ctx, req); err != nil {
			return nil, err
		}
		nc.CbteTipo, nc.Nro, nc.VtoPago = arca.CbteNotaCreditoE, req.Nro, dateStr(today)
	}
	if !r.Approved {
		return &EmitResult{Result: r}, nil
	}
	nc.CAE, nc.CAEVto = r.CAE, dateStr(r.CAEVto)
	nc.Observaciones = strings.Join(r.Observations, "\n")
	return s.storeEmitted(ctx, &nc, r)
}

// SyncResult summarizes an import from ARCA.
type SyncResult struct {
	Imported int      `json:"imported"`
	Errors   []string `json:"errors"`
}

// maxSyncPerType bounds how many vouchers one sync fetches per type.
const maxSyncPerType = 300

// SyncInvoices imports vouchers authorized in ARCA (for the configured points
// of sale) that are not in the local database yet, e.g. issued from another
// system with the same punto de venta.
func (s *Service) SyncInvoices(ctx context.Context) (*SyncResult, error) {
	st, err := s.Store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	res := &SyncResult{Errors: []string{}}
	type target struct {
		kind string
		pto  int
		tipo int
	}
	var targets []target
	if st.PtoVtaC != 0 {
		targets = append(targets, target{"C", st.PtoVtaC, arca.CbteFacturaC}, target{"C", st.PtoVtaC, arca.CbteNotaCreditoC})
	}
	if st.PtoVtaE != 0 {
		targets = append(targets, target{"E", st.PtoVtaE, arca.CbteFacturaE}, target{"E", st.PtoVtaE, arca.CbteNotaCreditoE})
	}
	if len(targets) == 0 {
		return nil, invalid("configurá al menos un punto de venta en Configuración")
	}
	for _, t := range targets {
		var last int64
		if t.kind == "C" {
			last, err = s.ARCA.FELastVoucher(ctx, t.pto, t.tipo)
		} else {
			last, err = s.ARCA.FEXLastVoucher(ctx, t.pto, t.tipo)
		}
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("tipo %d pto %d: %v", t.tipo, t.pto, err))
			continue
		}
		stored, err := s.Store.MaxNro(ctx, t.tipo, t.pto)
		if err != nil {
			return nil, err
		}
		from := stored + 1
		if last-from >= maxSyncPerType {
			from = last - maxSyncPerType + 1
		}
		for n := from; n <= last; n++ {
			if _, err := s.Store.FindInvoice(ctx, t.tipo, t.pto, n); err == nil {
				continue
			}
			var v *arca.Voucher
			if t.kind == "C" {
				v, err = s.ARCA.FEGetVoucher(ctx, t.pto, t.tipo, n)
			} else {
				v, err = s.ARCA.FEXGetVoucher(ctx, t.pto, t.tipo, n)
			}
			if err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("tipo %d nro %d: %v", t.tipo, n, err))
				continue
			}
			inv := &store.Invoice{
				Source: "arca", Kind: t.kind, CbteTipo: t.tipo, PtoVta: t.pto, Nro: n, Fecha: dateStr(v.Fecha),
				Concepto: v.Concepto, DocTipo: v.DocTipo, DocNro: v.DocNro, Cliente: v.Cliente, Domicilio: v.Domicilio,
				PaisDst: v.DstPais, Descripcion: v.Desc, Moneda: v.MonID, Cotizacion: v.MonCotiz, Total: v.Total,
				ServDesde: dateStr(v.ServDesde), ServHasta: dateStr(v.ServHasta), VtoPago: dateStr(v.VtoPago),
				CAE: v.CAE, CAEVto: dateStr(v.CAEVto),
				CuitPais: v.CuitPais, IDImpositivo: v.IDImpositivo, Idioma: v.Idioma,
			}
			for _, a := range v.Asociados {
				if orig, err := s.Store.FindInvoice(ctx, a.Tipo, a.PtoVta, a.Nro); err == nil {
					inv.AssocID = &orig.ID
					break
				}
			}
			if inv.Moneda == "" {
				inv.Moneda = "PES"
			}
			if inv.Cotizacion == 0 {
				inv.Cotizacion = 1
			}
			if t.kind == "E" && v.DstPais != 0 {
				inv.PaisDesc = s.countryName(ctx, v.DstPais)
			}
			if _, err := s.Store.InsertInvoice(ctx, inv); err != nil {
				return nil, err
			}
			res.Imported++
		}
	}
	_ = s.Store.SetValue(ctx, "last_invoice_sync", time.Now().Format(time.RFC3339))
	return res, nil
}

// ---------------------------------------------------------------- mailbox

// SyncMailbox fetches communication headers of the last 360 days in 31-day
// windows (the service limit). Listing does not mark messages as read.
func (s *Service) SyncMailbox(ctx context.Context) (int, error) {
	end := now()
	start := end.AddDate(0, 0, -359)
	n := 0
	for from := start; from.Before(end); from = from.AddDate(0, 0, 31) {
		to := from.AddDate(0, 0, 30)
		if to.After(end) {
			to = end
		}
		for page := 1; ; page++ {
			p, err := s.ARCA.VEList(ctx, arca.VEFilter{Desde: from, Hasta: to, Pagina: page, PorPag: 100})
			if err != nil {
				return n, err
			}
			for i := range p.Items {
				if err := s.Store.UpsertMessage(ctx, &p.Items[i]); err != nil {
					return n, err
				}
				n++
			}
			if page >= p.TotalPaginas {
				break
			}
		}
	}
	_ = s.Store.SetValue(ctx, "last_mailbox_sync", time.Now().Format(time.RFC3339))
	return n, nil
}

// ReadMessage returns a communication with its body. When the body was never
// fetched it calls consumirComunicacion, which marks it as read in ARCA.
func (s *Service) ReadMessage(ctx context.Context, id int64) (*arca.VEMessage, error) {
	m, err := s.Store.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Mensaje != "" {
		return m, nil
	}
	full, err := s.ARCA.VEConsume(ctx, id)
	if err != nil {
		return nil, err
	}
	if full.Mensaje == "" {
		full.Mensaje = "(La comunicación no tiene texto. Si tiene adjuntos, consultalos en ARCA.)"
	}
	if err := s.Store.UpsertMessage(ctx, full); err != nil {
		return nil, err
	}
	return s.Store.GetMessage(ctx, id)
}

// ---------------------------------------------------------------- helpers

// ValidCUIT checks the CUIT check digit.
func ValidCUIT(cuit int64) bool {
	s := strconv.FormatInt(cuit, 10)
	if len(s) != 11 {
		return false
	}
	weights := []int{5, 4, 3, 2, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i, w := range weights {
		sum += int(s[i]-'0') * w
	}
	dv := 11 - sum%11
	switch dv {
	case 11:
		dv = 0
	case 10:
		dv = 9
	}
	return dv == int(s[10]-'0')
}

// IsNotFound reports whether err means "no such row".
func IsNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }
