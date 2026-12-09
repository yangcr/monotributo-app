package arca

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/smallstep/pkcs7"
)

// Ticket is a WSAA access ticket (TA). It is valid for one service for ~12h.
type Ticket struct {
	Token      string
	Sign       string
	Expiration time.Time
}

// Valid reports whether the ticket can still be used for a few minutes.
func (t *Ticket) Valid() bool {
	return t != nil && t.Token != "" && time.Until(t.Expiration) > 5*time.Minute
}

// TicketStore persists tickets so that a restart does not request a new one:
// WSAA rejects a new login while the previous ticket is still valid
// (coe.alreadyAuthenticated).
type TicketStore interface {
	LoadTicket(ctx context.Context, env Env, service string) (*Ticket, error)
	SaveTicket(ctx context.Context, env Env, service string, t *Ticket) error
}

// Credentials is the certificate + private key registered in ARCA (WSASS in
// homologación, "Administración de Certificados Digitales" in production).
type Credentials struct {
	Cert *x509.Certificate
	Key  crypto.Signer
}

// LoadCredentials reads PEM files for the certificate and its RSA key.
func LoadCredentials(certPath, keyPath string) (*Credentials, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer el certificado: %w", err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer la clave privada: %w", err)
	}
	cb, _ := pem.Decode(certPEM)
	if cb == nil {
		return nil, errors.New("el certificado no está en formato PEM")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, fmt.Errorf("certificado inválido: %w", err)
	}
	kb, _ := pem.Decode(keyPEM)
	if kb == nil {
		return nil, errors.New("la clave privada no está en formato PEM")
	}
	var key crypto.Signer
	switch kb.Type {
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(kb.Bytes)
	default:
		var k any
		k, err = x509.ParsePKCS8PrivateKey(kb.Bytes)
		if err == nil {
			var ok bool
			if key, ok = k.(*rsa.PrivateKey); !ok {
				err = errors.New("la clave privada debe ser RSA")
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("clave privada inválida: %w", err)
	}
	return &Credentials{Cert: cert, Key: key}, nil
}

type wsaa struct {
	soap  *soapClient
	url   string
	env   Env
	creds *Credentials
	store TicketStore

	mu      sync.Mutex
	tickets map[string]*Ticket
}

// ticket returns a valid ticket for service, logging in when needed.
func (w *wsaa) ticket(ctx context.Context, service string) (*Ticket, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if t := w.tickets[service]; t.Valid() {
		return t, nil
	}
	if w.store != nil {
		if t, err := w.store.LoadTicket(ctx, w.env, service); err == nil && t.Valid() {
			w.tickets[service] = t
			return t, nil
		}
	}
	if w.creds == nil {
		return nil, errors.New("no hay certificado configurado (ARCA_CERT_PATH / ARCA_KEY_PATH)")
	}
	t, err := w.login(ctx, service)
	if err != nil {
		return nil, err
	}
	w.tickets[service] = t
	if w.store != nil {
		_ = w.store.SaveTicket(ctx, w.env, service, t)
	}
	return t, nil
}

func (w *wsaa) login(ctx context.Context, service string) (*Ticket, error) {
	now := time.Now()
	tra := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>`+
		`<loginTicketRequest version="1.0"><header>`+
		`<uniqueId>%d</uniqueId><generationTime>%s</generationTime><expirationTime>%s</expirationTime>`+
		`</header><service>%s</service></loginTicketRequest>`,
		rand.Uint32(),
		now.Add(-10*time.Minute).Format(time.RFC3339),
		now.Add(10*time.Minute).Format(time.RFC3339),
		esc(service))

	sd, err := pkcs7.NewSignedData([]byte(tra))
	if err != nil {
		return nil, err
	}
	sd.SetDigestAlgorithm(pkcs7.OIDDigestAlgorithmSHA256)
	if err := sd.AddSigner(w.creds.Cert, w.creds.Key, pkcs7.SignerInfoConfig{}); err != nil {
		return nil, fmt.Errorf("no se pudo firmar el TRA: %w", err)
	}
	cms, err := sd.Finish()
	if err != nil {
		return nil, err
	}

	body := `<loginCms xmlns="http://wsaa.view.sua.dvadac.desein.afip.gov"><in0>` +
		base64.StdEncoding.EncodeToString(cms) + `</in0></loginCms>`
	var resp struct {
		Return string `xml:"loginCmsReturn"`
	}
	if err := w.soap.call(ctx, w.url, "", soap11, body, &resp); err != nil {
		var f *SOAPFault
		if errors.As(err, &f) && strings.Contains(f.Code, "alreadyAuthenticated") {
			return nil, errors.New("WSAA: ya existe un ticket vigente para este certificado y servicio, emitido fuera de esta app; esperá a que venza (hasta 12 h) o usá otro certificado")
		}
		return nil, fmt.Errorf("WSAA %s: %w", service, err)
	}
	var ta struct {
		Header struct {
			Expiration string `xml:"expirationTime"`
		} `xml:"header"`
		Credentials struct {
			Token string `xml:"token"`
			Sign  string `xml:"sign"`
		} `xml:"credentials"`
	}
	if err := xml.Unmarshal([]byte(resp.Return), &ta); err != nil {
		return nil, fmt.Errorf("ticket de acceso inválido: %w", err)
	}
	exp, err := time.Parse(time.RFC3339Nano, ta.Header.Expiration)
	if err != nil {
		exp = now.Add(11 * time.Hour)
	}
	return &Ticket{Token: ta.Credentials.Token, Sign: ta.Credentials.Sign, Expiration: exp}, nil
}
