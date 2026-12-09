package arca

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/xml"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/smallstep/pkcs7"
)

func testCreds(t *testing.T) *Credentials {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	return &Credentials{Cert: cert, Key: key}
}

const loginResp = `<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body>
<loginCmsResponse xmlns="http://wsaa.view.sua.dvadac.desein.afip.gov"><loginCmsReturn>&lt;?xml version="1.0" encoding="UTF-8"?&gt;
&lt;loginTicketResponse version="1.0"&gt;&lt;header&gt;&lt;expirationTime&gt;2099-01-01T12:00:00.000-03:00&lt;/expirationTime&gt;&lt;/header&gt;
&lt;credentials&gt;&lt;token&gt;TOKEN123&lt;/token&gt;&lt;sign&gt;SIGN456&lt;/sign&gt;&lt;/credentials&gt;&lt;/loginTicketResponse&gt;</loginCmsReturn></loginCmsResponse>
</soapenv:Body></soapenv:Envelope>`

const caeResp = `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body>
<FECAESolicitarResponse xmlns="http://ar.gov.afip.dif.FEV1/"><FECAESolicitarResult>
<FeCabResp><Cuit>20111111112</Cuit><PtoVta>2</PtoVta><CbteTipo>11</CbteTipo><Resultado>A</Resultado></FeCabResp>
<FeDetResp><FECAEDetResponse><Concepto>2</Concepto><CbteDesde>8</CbteDesde><Resultado>A</Resultado><CAE>76123456789012</CAE>
<CbteFch>20261206</CbteFch><CAEFchVto>20261216</CAEFchVto>
<Observaciones><Obs><Code>10217</Code><Msg>Observación de prueba</Msg></Obs></Observaciones>
</FECAEDetResponse></FeDetResp></FECAESolicitarResult></FECAESolicitarResponse></soap:Body></soap:Envelope>`

func TestFEAuthorizeFlow(t *testing.T) {
	creds := testCreds(t)
	var feBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/wsaa":
			// The CMS must be a valid PKCS#7 SignedData with the TRA inside.
			var env struct {
				In0 string `xml:"Body>loginCms>in0"`
			}
			if err := xml.Unmarshal(b, &env); err != nil {
				t.Errorf("wsaa body: %v", err)
			}
			der, _ := base64.StdEncoding.DecodeString(env.In0)
			p7, err := pkcs7.Parse(der)
			if err != nil {
				t.Errorf("cms inválido: %v", err)
			} else {
				if err := p7.Verify(); err != nil {
					t.Errorf("firma inválida: %v", err)
				}
				if !strings.Contains(string(p7.Content), "<service>wsfe</service>") {
					t.Errorf("TRA sin servicio: %s", p7.Content)
				}
			}
			io.WriteString(w, loginResp)
		case "/wsfe":
			if got := r.Header.Get("SOAPAction"); got != `"http://ar.gov.afip.dif.FEV1/FECAESolicitar"` {
				t.Errorf("SOAPAction = %s", got)
			}
			feBody = string(b)
			io.WriteString(w, caeResp)
		}
	}))
	defer srv.Close()

	c := &SOAPClient{env: EnvHomo, cuit: 20111111112, ep: Endpoints{WSAA: srv.URL + "/wsaa", WSFE: srv.URL + "/wsfe"}, soap: newSOAPClient(false)}
	c.auth = &wsaa{soap: c.soap, url: c.ep.WSAA, env: EnvHomo, creds: creds, tickets: map[string]*Ticket{}}

	d := time.Date(2026, 12, 6, 0, 0, 0, 0, ArgentinaTZ)
	res, err := c.FEAuthorize(context.Background(), FERequest{
		PtoVta: 2, CbteTipo: CbteFacturaC, Nro: 8, Concepto: ConceptoServicios, DocTipo: DocConsumidorFinal,
		CondIVARecept: 5, Fecha: d, Total: 1234.5, ServDesde: d, ServHasta: d, VtoPago: d, MonID: "PES",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Approved || res.CAE != "76123456789012" || res.CAEVto.Format("20060102") != "20261216" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if len(res.Observations) != 1 || !strings.Contains(res.Observations[0], "10217") {
		t.Fatalf("observaciones: %v", res.Observations)
	}
	for _, want := range []string{"<Token>TOKEN123</Token>", "<ImpTotal>1234.50</ImpTotal>", "<ImpNeto>1234.50</ImpNeto>",
		"<CbteFch>20261206</CbteFch>", "<CondicionIVAReceptorId>5</CondicionIVAReceptorId>", "<MonCotiz>1.000000</MonCotiz>"} {
		if !strings.Contains(feBody, want) {
			t.Errorf("falta %s en el request", want)
		}
	}
	if strings.Contains(feBody, "CanMisMonExt") {
		t.Error("CanMisMonExt no debe informarse para PES")
	}
}

func TestSOAPFault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		io.WriteString(w, `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body><soapenv:Fault>
<faultcode>ns1:coe.alreadyAuthenticated</faultcode><faultstring>El CEE ya posee un TA valido</faultstring></soapenv:Fault></soapenv:Body></soapenv:Envelope>`)
	}))
	defer srv.Close()
	w := &wsaa{soap: newSOAPClient(false), url: srv.URL, env: EnvHomo, creds: testCreds(t), tickets: map[string]*Ticket{}}
	_, err := w.ticket(context.Background(), ServiceWSFE)
	if err == nil || !strings.Contains(err.Error(), "ticket vigente") {
		t.Fatalf("error esperado por alreadyAuthenticated, obtuve %v", err)
	}
}

func TestMTOMRootPart(t *testing.T) {
	raw := "--uuid:abc\r\nContent-Type: application/xop+xml; charset=UTF-8; type=\"application/soap+xml\"\r\n\r\n" +
		`<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body><ns1:consumirComunicacionResponse xmlns:ns1="http://ve.tecno.afip.gov.ar/domain/service/ws"><ns2:Comunicacion xmlns:ns2="http://ve.tecno.afip.gov.ar/domain/service/ws"><idComunicacion>5</idComunicacion><asunto>Hola</asunto><estado>2</estado><mensaje>Cuerpo</mensaje></ns2:Comunicacion></ns1:consumirComunicacionResponse></soap:Body></soap:Envelope>` +
		"\r\n--uuid:abc--\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", `multipart/related; type="application/xop+xml"; boundary="uuid:abc"; start-info="application/soap+xml"`)
		io.WriteString(w, raw)
	}))
	defer srv.Close()
	var r struct {
		C veItem `xml:"Comunicacion"`
	}
	if err := newSOAPClient(false).call(context.Background(), srv.URL, "", soap12, "<x/>", &r); err != nil {
		t.Fatal(err)
	}
	m := r.C.toMessage()
	if m.ID != 5 || m.Mensaje != "Cuerpo" || m.Estado != 2 {
		t.Fatalf("mensaje: %+v", m)
	}
}

func TestParseEnvLocksProduction(t *testing.T) {
	if _, err := ParseEnv("prod", false); err == nil {
		t.Fatal("prod sin opt-in debe fallar")
	}
	if e, err := ParseEnv("homo", false); err != nil || e != EnvHomo {
		t.Fatal("homo debe aceptarse")
	}
}

func TestCategoryLetter(t *testing.T) {
	for in, want := range map[string]string{"D LOCACIONES DE SERVICIOS": "D", "H VENTA DE COSAS MUEBLES": "H", "": "", "T3 CAT II": ""} {
		if got := categoryLetter(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
