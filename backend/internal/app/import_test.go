package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/pdfcpu/pdfcpu/pkg/api"

	"monotributo/internal/arca"
	"monotributo/internal/pdfqr"
	"monotributo/internal/store"
)

const testCUIT = 20111111112

// invoicePDF builds a one-page PDF holding an ARCA QR for d (synthetic data).
func invoicePDF(t *testing.T, d pdfqr.Data) []byte {
	t.Helper()
	js, _ := json.Marshal(d)
	url := "https://www.arca.gob.ar/fe/qr/?p=" + base64.StdEncoding.EncodeToString(js)
	m, err := qrcode.NewQRCodeWriter().EncodeWithoutHint(url, gozxing.BarcodeFormat_QR_CODE, 256, 256)
	if err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, m); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := api.ImportImages(context.Background(), nil, &out, []io.Reader{&img}, nil, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func testService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"), arca.EnvMock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(arca.NewMockClient(testCUIT), st, testCUIT, slog.New(slog.DiscardHandler))
}

func TestImportPDFs(t *testing.T) {
	s := testService(t)
	ctx := context.Background()
	// A previous invoice to the same foreign client supplies its name and country.
	if _, err := s.Store.InsertInvoice(ctx, &store.Invoice{
		Source: "arca", Kind: "E", CbteTipo: 19, PtoVta: 3, Nro: 1, Fecha: "2026-12-01", Moneda: "PES", Cotizacion: 1, Total: 10,
		Cliente: "Acme Corp", PaisDst: 212, PaisDesc: "ESTADOS UNIDOS", CuitPais: 55000002126, Idioma: 2, Concepto: 2,
	}); err != nil {
		t.Fatal(err)
	}
	q := pdfqr.Data{Ver: 1, Fecha: "2026-11-02", CUIT: testCUIT, PtoVta: 2, TipoCmp: 19, NroCmp: 28, Importe: 2943000,
		Moneda: "PES", Ctz: 1, TipoDocRec: 80, NroDocRec: 55000002126, TipoCodAut: "E", CodAut: 86440571116875}
	other := q
	other.CUIT, other.NroCmp = 27301234568, 29

	files := []ImportFile{
		{Name: "a.pdf", Data: invoicePDF(t, q)},
		{Name: "a-again.pdf", Data: invoicePDF(t, q)},
		{Name: "otra-cuit.pdf", Data: invoicePDF(t, other)},
		{Name: "no-es-pdf.pdf", Data: []byte("hola")},
	}
	res, err := s.ImportPDFs(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	if res.Imported != 1 || res.Duplicates != 1 || res.Errors != 2 {
		t.Fatalf("resultado: %+v", res)
	}
	inv, err := s.Store.FindInvoice(ctx, 19, 2, 28)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Source != "pdf" || inv.Fecha != "2026-11-02" || inv.Total != 2943000 || inv.CAE != "86440571116875" ||
		inv.Cliente != "Acme Corp" || inv.PaisDesc != "ESTADOS UNIDOS" || inv.CuitPais != 55000002126 || inv.Kind != "E" {
		t.Fatalf("factura importada: %+v", inv)
	}
}

func TestParseQRURL(t *testing.T) {
	// Example from ARCA's QR specification (URL-safe and unpadded variants must also parse).
	js := `{"ver":1,"fecha":"2020-10-13","cuit":30000000007,"ptoVta":10,"tipoCmp":1,"nroCmp":94,"importe":12100,"moneda":"DOL","ctz":65,"tipoDocRec":80,"nroDocRec":20000000001,"tipoCodAut":"E","codAut":70417054367476}`
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawURLEncoding} {
		d, err := pdfqr.Parse("https://www.afip.gob.ar/fe/qr/?p=" + enc.EncodeToString([]byte(js)))
		if err != nil {
			t.Fatal(err)
		}
		if d.NroCmp != 94 || d.Moneda != "DOL" || d.Ctz != 65 || d.CodAut != 70417054367476 {
			t.Fatalf("%+v", d)
		}
	}
	if _, err := pdfqr.Parse("https://example.com/"); err == nil {
		t.Fatal("una URL que no es de ARCA debe fallar")
	}
}
