package arca

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

type soapVersion int

const (
	soap11 soapVersion = iota
	soap12
)

const (
	nsSoap11 = "http://schemas.xmlsoap.org/soap/envelope/"
	nsSoap12 = "http://www.w3.org/2003/05/soap-envelope"
)

// soapClient performs raw SOAP calls. Bodies are passed already serialized.
type soapClient struct {
	http  *http.Client
	debug bool
}

func newSOAPClient(debug bool) *soapClient {
	return &soapClient{
		http:  &http.Client{Timeout: 60 * time.Second},
		debug: debug,
	}
}

// SOAPFault is a fault returned by the remote service.
type SOAPFault struct {
	Code   string
	String string
}

func (f *SOAPFault) Error() string {
	return fmt.Sprintf("SOAP fault %s: %s", f.Code, strings.TrimSpace(f.String))
}

type envelope struct {
	Body struct {
		Inner []byte `xml:",innerxml"`
	} `xml:"Body"`
}

type fault struct {
	// SOAP 1.1
	FaultCode   string `xml:"faultcode"`
	FaultString string `xml:"faultstring"`
	// SOAP 1.2
	Code struct {
		Value string `xml:"Value"`
	} `xml:"Code"`
	Reason struct {
		Text string `xml:"Text"`
	} `xml:"Reason"`
}

// call posts body (the content of soap:Body) to url and unmarshals the first
// element of the response body into out.
func (c *soapClient) call(ctx context.Context, url, action string, ver soapVersion, body string, out any) error {
	ns := nsSoap11
	if ver == soap12 {
		ns = nsSoap12
	}
	payload := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<soap:Envelope xmlns:soap="` + ns + `"><soap:Header/><soap:Body>` + body + `</soap:Body></soap:Envelope>`

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(payload))
	if err != nil {
		return err
	}
	if ver == soap12 {
		ct := "application/soap+xml; charset=utf-8"
		if action != "" {
			ct += `; action="` + action + `"`
		}
		req.Header.Set("Content-Type", ct)
	} else {
		req.Header.Set("Content-Type", "text/xml; charset=utf-8")
		req.Header.Set("SOAPAction", `"`+action+`"`)
	}

	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ARCA no respondió (%s): %w", url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if c.debug {
		slog.Debug("soap call", "url", url, "action", action, "status", resp.StatusCode, "ms", time.Since(start).Milliseconds(), "response", truncate(string(raw), 4000))
	}

	xmlBody, err := rootPart(resp.Header.Get("Content-Type"), raw)
	if err != nil {
		return err
	}

	var env envelope
	if err := xml.Unmarshal(xmlBody, &env); err != nil {
		return fmt.Errorf("respuesta SOAP inválida (HTTP %d): %w: %s", resp.StatusCode, err, truncate(string(raw), 300))
	}
	inner := bytes.TrimSpace(env.Body.Inner)
	if isFault(inner) {
		var f fault
		_ = xml.Unmarshal(inner, &f)
		sf := &SOAPFault{Code: f.FaultCode, String: f.FaultString}
		if sf.Code == "" {
			sf.Code, sf.String = f.Code.Value, f.Reason.Text
		}
		return sf
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("ARCA respondió HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	if out == nil {
		return nil
	}
	if err := xml.Unmarshal(inner, out); err != nil {
		return fmt.Errorf("no se pudo interpretar la respuesta de ARCA: %w", err)
	}
	return nil
}

func isFault(inner []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(inner))
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se.Name.Local == "Fault"
		}
	}
}

// rootPart extracts the SOAP envelope from an MTOM (multipart/related)
// response; plain responses are returned unchanged.
func rootPart(contentType string, raw []byte) ([]byte, error) {
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(mt, "multipart/") {
		return raw, nil
	}
	mr := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	part, err := mr.NextPart()
	if err != nil {
		return nil, fmt.Errorf("respuesta MTOM inválida: %w", err)
	}
	return io.ReadAll(part)
}

// esc escapes a value for inclusion as XML character data.
func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
