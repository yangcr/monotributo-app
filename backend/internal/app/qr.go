package app

import (
	"encoding/base64"
	"encoding/json"
	"strconv"

	"monotributo/internal/store"
)

// QRURL builds the QR payload URL required on printed vouchers
// (RG 4892, "Especificaciones técnicas del código QR").
func QRURL(cuit int64, inv *store.Invoice) string {
	if inv.CAE == "" {
		return ""
	}
	codAut, _ := strconv.ParseInt(inv.CAE, 10, 64)
	p := map[string]any{
		"ver":        1,
		"fecha":      inv.Fecha,
		"cuit":       cuit,
		"ptoVta":     inv.PtoVta,
		"tipoCmp":    inv.CbteTipo,
		"nroCmp":     inv.Nro,
		"importe":    inv.Total,
		"moneda":     inv.Moneda,
		"ctz":        inv.Cotizacion,
		"tipoCodAut": "E",
		"codAut":     codAut,
	}
	if inv.DocTipo != 0 {
		p["tipoDocRec"] = inv.DocTipo
		p["nroDocRec"] = inv.DocNro
	}
	raw, _ := json.Marshal(p)
	return "https://www.afip.gob.ar/fe/qr/?p=" + base64.StdEncoding.EncodeToString(raw)
}
