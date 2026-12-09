// Package pdfqr reads the ARCA QR code (RG 4892) embedded in an invoice PDF.
//
// The QR encodes https://www.arca.gob.ar/fe/qr/?p=<base64 JSON> with the
// fiscal identity of the voucher (CUIT, type, point of sale, number, date,
// amount, currency, receptor and CAE), so it is a reliable source for
// importing vouchers that the web services cannot query, such as those issued
// from "Comprobantes en línea".
package pdfqr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// Data is the QR payload (ARCA spec, version 1).
type Data struct {
	Ver        int     `json:"ver"`
	Fecha      string  `json:"fecha"` // YYYY-MM-DD
	CUIT       int64   `json:"cuit"`
	PtoVta     int     `json:"ptoVta"`
	TipoCmp    int     `json:"tipoCmp"`
	NroCmp     int64   `json:"nroCmp"`
	Importe    float64 `json:"importe"`
	Moneda     string  `json:"moneda"`
	Ctz        float64 `json:"ctz"`
	TipoDocRec int     `json:"tipoDocRec"`
	NroDocRec  int64   `json:"nroDocRec"`
	TipoCodAut string  `json:"tipoCodAut"` // E = CAE, A = CAEA
	CodAut     int64   `json:"codAut"`
}

// ErrNoQR means no ARCA QR code was found in the PDF.
var ErrNoQR = errors.New("no se encontró el código QR de ARCA en el PDF")

// FromPDF extracts and decodes the ARCA QR of the first page that has one.
func FromPDF(pdf []byte) (*Data, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	pages, err := api.ExtractImagesRaw(context.Background(), bytes.NewReader(pdf), nil, conf)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el PDF: %w", err)
	}
	reader := qrcode.NewQRCodeReader()
	hints := map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true}
	seen := map[int]bool{}
	for _, imgs := range pages {
		for _, im := range imgs {
			if seen[im.ObjNr] {
				continue
			}
			seen[im.ObjNr] = true
			img, _, err := image.Decode(im)
			if err != nil {
				continue
			}
			// The QR is square; skip logos and other artwork.
			if b := img.Bounds(); b.Dx() < 64 || b.Dx() != b.Dy() {
				continue
			}
			bmp, err := gozxing.NewBinaryBitmapFromImage(quietZone(img))
			if err != nil {
				continue
			}
			res, err := reader.Decode(bmp, hints)
			if err != nil {
				continue
			}
			if d, err := Parse(res.GetText()); err == nil {
				return d, nil
			}
		}
	}
	return nil, ErrNoQR
}

// Parse decodes an ARCA QR URL.
func Parse(raw string) (*Data, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.Contains(u.Path, "/fe/qr") {
		return nil, ErrNoQR
	}
	p := u.Query().Get("p")
	// The spec says base64; some issuers use the URL-safe alphabet or drop padding.
	p = strings.NewReplacer("-", "+", "_", "/", " ", "+").Replace(p)
	p = strings.TrimRight(p, "=")
	b, err := base64.RawStdEncoding.DecodeString(p)
	if err != nil {
		return nil, fmt.Errorf("QR de ARCA ilegible: %w", err)
	}
	var d Data
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("QR de ARCA ilegible: %w", err)
	}
	if d.CUIT == 0 || d.TipoCmp == 0 || d.NroCmp == 0 || d.Fecha == "" {
		return nil, errors.New("QR de ARCA incompleto")
	}
	return &d, nil
}

// quietZone pads the image with a white border: QR images cropped to the
// modules decode unreliably without one.
func quietZone(src image.Image) image.Image {
	b := src.Bounds()
	pad := b.Dx() / 8
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()+2*pad, b.Dy()+2*pad))
	for i := range dst.Pix {
		dst.Pix[i] = 0xff
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.Set(x-b.Min.X+pad, y-b.Min.Y+pad, src.At(x, y))
		}
	}
	return dst
}
