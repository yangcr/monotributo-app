// Package api exposes the HTTP JSON API and serves the built frontend.
package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/monotributo"
	"monotributo/internal/store"
)

// Options configures the API.
type Options struct {
	Service      *app.Service
	Log          *slog.Logger
	PasswordHash []byte // bcrypt; nil disables login
	StaticDir    string
	CertInfo     func() *CertInfo
	ReadOnly     bool // ARCA_READ_ONLY: no se emiten comprobantes
}

// CertInfo describes the configured ARCA certificate.
type CertInfo struct {
	Configured bool      `json:"configured"`
	Subject    string    `json:"subject,omitempty"`
	Alias      string    `json:"alias,omitempty"`
	CUIT       string    `json:"cuit,omitempty"`
	NotAfter   time.Time `json:"notAfter,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type server struct {
	Options
	svc *app.Service

	loginMu  sync.Mutex
	calcMu   sync.Mutex
	failures map[string][]time.Time
}

const sessionCookie = "mono_session"

// Handler builds the HTTP handler.
func Handler(o Options) http.Handler {
	s := &server{Options: o, svc: o.Service, failures: map[string][]time.Time{}}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "env": s.svc.ARCA.Env()})
	})
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/dashboard", s.dashboard)
	api.HandleFunc("GET /api/profile", s.profile)
	api.HandleFunc("GET /api/billing", s.billing)

	api.HandleFunc("GET /api/invoices", s.listInvoices)
	api.HandleFunc("POST /api/invoices", s.emit)
	api.HandleFunc("GET /api/invoices/{id}", s.getInvoice)
	api.HandleFunc("POST /api/invoices/{id}/credit-note", s.creditNote)
	api.HandleFunc("POST /api/invoices/sync", s.syncInvoices)
	api.HandleFunc("POST /api/invoices/import", s.importInvoices)

	api.HandleFunc("GET /api/params/countries", s.params(s.svc.Countries))
	api.HandleFunc("GET /api/params/country-cuits", s.params(s.svc.CountryCUITs))
	api.HandleFunc("GET /api/params/cond-iva", s.params(s.svc.CondicionesIVA))
	api.HandleFunc("GET /api/params/cotizacion", s.cotizacion)
	api.HandleFunc("GET /api/params/points-of-sale", s.pointsOfSale)

	api.HandleFunc("GET /api/clients", s.listClients)
	api.HandleFunc("POST /api/clients", s.saveClient)
	api.HandleFunc("PUT /api/clients/{id}", s.saveClient)
	api.HandleFunc("DELETE /api/clients/{id}", s.deleteClient)

	api.HandleFunc("GET /api/cuotas", s.cuotas)
	api.HandleFunc("POST /api/cuotas/{period}/pay", s.payCuota)
	api.HandleFunc("DELETE /api/cuotas/{period}/pay", s.unpayCuota)

	api.HandleFunc("GET /api/mailbox", s.listMail)
	api.HandleFunc("POST /api/mailbox/sync", s.syncMail)
	api.HandleFunc("POST /api/mailbox/{id}/read", s.readMail)

	api.HandleFunc("GET /api/monotributo/tabla", s.getCategoryTable)
	api.HandleFunc("POST /api/monotributo/tabla", s.refreshCategoryTable)
	api.HandleFunc("GET /api/calculator", s.getCalculator)
	api.HandleFunc("PATCH /api/calculator", s.patchCalculator)
	api.HandleFunc("PUT /api/calculator/rows", s.putCalculatorRows)
	api.HandleFunc("GET /api/settings", s.getSettings)
	api.HandleFunc("PUT /api/settings", s.putSettings)
	api.HandleFunc("GET /api/arca/status", s.arcaStatus)

	mux.Handle("/api/", s.requireAuth(api))
	mux.Handle("/", s.static())

	return s.logRequests(securityHeaders(mux))
}

// ---------------------------------------------------------------- middleware

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
		}
	})
}

func (s *server) authEnabled() bool { return len(s.PasswordHash) > 0 }

func (s *server) authed(r *http.Request) bool {
	if !s.authEnabled() {
		return true
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && s.svc.Store.SessionValid(r.Context(), c.Value)
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			writeErr(w, http.StatusUnauthorized, "sesión requerida")
			return
		}
		// Mutations must be JSON: blocks cross-site form posts (CSRF).
		if r.Method != http.MethodGet && r.ContentLength != 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeErr(w, http.StatusUnsupportedMediaType, "se espera application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- auth

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": s.authed(r),
		"authEnabled":   s.authEnabled(),
		"env":           s.svc.ARCA.Env(),
		"readOnly":      s.ReadOnly,
	})
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// Login throttling: 5 failures per IP, and 30 overall, in 15 minutes. The
// global cap stops guessing from many addresses once the app is public.
const (
	failWindow    = 15 * time.Minute
	failPerIP     = 5
	failGlobal    = 30
	globalFailKey = "*"
)

func (s *server) tooManyFailures(ip string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	for k, ts := range s.failures {
		recent := ts[:0]
		for _, t := range ts {
			if time.Since(t) < failWindow {
				recent = append(recent, t)
			}
		}
		if len(recent) == 0 {
			delete(s.failures, k)
		} else {
			s.failures[k] = recent
		}
	}
	return len(s.failures[ip]) >= failPerIP || len(s.failures[globalFailKey]) >= failGlobal
}

func (s *server) recordFailure(ip string) {
	s.loginMu.Lock()
	now := time.Now()
	s.failures[ip] = append(s.failures[ip], now)
	s.failures[globalFailKey] = append(s.failures[globalFailKey], now)
	s.loginMu.Unlock()
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": true})
		return
	}
	ip := clientIP(r)
	if s.tooManyFailures(ip) {
		writeErr(w, http.StatusTooManyRequests, "demasiados intentos, probá de nuevo en 15 minutos")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &body) {
		return
	}
	if bcrypt.CompareHashAndPassword(s.PasswordHash, []byte(body.Password)) != nil {
		s.recordFailure(ip)
		time.Sleep(500 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "contraseña incorrecta")
		return
	}
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	token := base64.RawURLEncoding.EncodeToString(buf)
	exp := time.Now().Add(30 * 24 * time.Hour)
	if err := s.svc.Store.CreateSession(r.Context(), token, exp); err != nil {
		s.fail(w, err)
		return
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", Expires: exp, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.svc.Store.DeleteSession(r.Context(), c.Value)
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

// ---------------------------------------------------------------- handlers

func (s *server) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.svc.GetDashboard(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) profile(w http.ResponseWriter, r *http.Request) {
	p, err := s.svc.Profile(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) billing(w http.ResponseWriter, r *http.Request) {
	months, total, desde, hasta, err := s.svc.Billing(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"months": months, "total": total, "desde": desde, "hasta": hasta})
}

func (s *server) listInvoices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	invs, err := s.svc.Store.ListInvoices(r.Context(), store.InvoiceFilter{
		Desde: q.Get("desde"), Hasta: q.Get("hasta"), Kind: q.Get("kind"), Query: q.Get("q"), Limit: limit,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, invs)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// InvoiceDetail adds what the printable view needs.
type InvoiceDetail struct {
	*store.Invoice
	QR        string         `json:"qrUrl"`
	Emisor    map[string]any `json:"emisor"`
	HasCredit bool           `json:"hasCredit"`
	Assoc     *store.Invoice `json:"assoc,omitempty"`
}

func (s *server) getInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "id inválido")
		return
	}
	inv, err := s.svc.Store.GetInvoice(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	st, _ := s.svc.Store.GetSettings(r.Context())
	emisor := map[string]any{
		"cuit": s.svc.CUIT, "razonSocial": st.RazonSocial, "domicilio": st.DomicilioCom,
		"ingresosBrutos": st.IngresosBrutos, "inicioActividades": st.InicioActividad,
		"condicionIva": "Responsable Monotributo",
	}
	if p, err := s.svc.Store.GetPadron(r.Context(), s.svc.CUIT); err == nil {
		if st.RazonSocial == "" {
			emisor["razonSocial"] = p.Nombre
		}
		if st.DomicilioCom == "" {
			emisor["domicilio"] = strings.TrimSpace(p.Domicilio + ", " + p.Localidad + ", " + p.Provincia)
		}
	}
	d := InvoiceDetail{Invoice: inv, Emisor: emisor, QR: app.QRURL(s.svc.CUIT, inv)}
	d.HasCredit, _ = s.svc.Store.HasCreditFor(r.Context(), inv.ID)
	if inv.AssocID != nil {
		d.Assoc, _ = s.svc.Store.GetInvoice(r.Context(), *inv.AssocID)
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) emit(w http.ResponseWriter, r *http.Request) {
	var in app.NewInvoiceInput
	if !decode(w, r, &in) {
		return
	}
	res, err := s.svc.Emit(r.Context(), in)
	if err != nil {
		s.fail(w, err)
		return
	}
	status := http.StatusCreated
	if res.Invoice == nil {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, res)
}

func (s *server) creditNote(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "id inválido")
		return
	}
	res, err := s.svc.CreditNote(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	status := http.StatusCreated
	if res.Invoice == nil {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, res)
}

// importInvoices receives invoice PDFs as base64 inside JSON (which keeps the
// JSON-only CSRF guard) and imports them from their ARCA QR code.
func (s *server) importInvoices(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Files []struct {
			Name string `json:"name"`
			Data []byte `json:"data"` // base64
		} `json:"files"`
	}
	if !decodeMax(w, r, &req, 64<<20) {
		return
	}
	if len(req.Files) == 0 {
		writeErr(w, http.StatusBadRequest, "no se recibieron archivos")
		return
	}
	if len(req.Files) > 200 {
		writeErr(w, http.StatusBadRequest, "máximo 200 archivos por vez")
		return
	}
	files := make([]app.ImportFile, len(req.Files))
	for i, f := range req.Files {
		files[i] = app.ImportFile{Name: f.Name, Data: f.Data}
	}
	res, err := s.svc.ImportPDFs(r.Context(), files)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// getCategoryTable returns the category table in use and where it came from.
func (s *server) getCategoryTable(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"table": monotributo.Current(), "status": s.svc.CategoryTableStatus()})
}

func (s *server) refreshCategoryTable(w http.ResponseWriter, r *http.Request) {
	if s.svc.ARCA.Env() == arca.EnvMock {
		writeErr(w, http.StatusBadRequest, "en modo simulación no se consulta ARCA")
		return
	}
	st, err := s.svc.RefreshCategoryTable(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// The "¿cuánto facturar?" calculator: its rows (user-defined expense items)
// and the remembered amounts. Local only, never sent to ARCA.
const (
	calculatorKey     = "calculator"
	calculatorRowsKey = "calculator_rows"
)

// CalcRow is one expense item of the calculator.
type CalcRow struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Default *float64 `json:"default,omitempty"` // initial amount when nothing is remembered
	Persist bool     `json:"persist"`           // remember the last amount typed
	Kind    string   `json:"kind,omitempty"`    // "monotributo": filled with the category's cuota
}

func f64(v float64) *float64 { return &v }

// defaultCalcRows is what a new installation starts with; each user edits it.
var defaultCalcRows = []CalcRow{
	{ID: "vivienda", Label: "Alquiler o expensas", Persist: true},
	{ID: "servicios", Label: "Servicios (luz, gas, internet)", Persist: true},
	{ID: "tarjetas", Label: "Tarjetas de crédito", Persist: false},
	{ID: "monotributo", Label: "Monotributo", Persist: true, Kind: "monotributo"},
	{ID: "comida", Label: "Supermercado y comida", Persist: true},
	{ID: "ahorro", Label: "Ahorro", Persist: true, Default: f64(0)},
}

var reCalcID = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

func (s *server) calcRows(r *http.Request) []CalcRow {
	if raw, err := s.svc.Store.GetValue(r.Context(), calculatorRowsKey); err == nil && raw != "" {
		var rows []CalcRow
		if json.Unmarshal([]byte(raw), &rows) == nil {
			return rows
		}
	}
	return defaultCalcRows
}

func (s *server) getCalculator(w http.ResponseWriter, r *http.Request) {
	vals := map[string]float64{}
	if raw, err := s.svc.Store.GetValue(r.Context(), calculatorKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &vals)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": s.calcRows(r), "values": vals})
}

// putCalculatorRows replaces the rows and drops remembered amounts of rows
// that no longer exist or are no longer remembered.
func (s *server) putCalculatorRows(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rows []CalcRow `json:"rows"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Rows) > 30 {
		writeErr(w, http.StatusBadRequest, "máximo 30 rubros")
		return
	}
	seen := map[string]bool{}
	mono := 0
	for i := range req.Rows {
		row := &req.Rows[i]
		row.Label = strings.TrimSpace(row.Label)
		switch {
		case !reCalcID.MatchString(row.ID) || seen[row.ID]:
			writeErr(w, http.StatusBadRequest, "identificador de rubro inválido o repetido: "+row.ID)
			return
		case row.Label == "" || len([]rune(row.Label)) > 60:
			writeErr(w, http.StatusBadRequest, "cada rubro necesita un nombre de hasta 60 caracteres")
			return
		case row.Default != nil && (*row.Default < 0 || *row.Default > 1e12):
			writeErr(w, http.StatusBadRequest, "monto inicial inválido en "+row.Label)
			return
		case row.Kind != "" && row.Kind != "monotributo":
			writeErr(w, http.StatusBadRequest, "tipo de rubro inválido: "+row.Kind)
			return
		}
		if row.Kind == "monotributo" {
			mono++
			row.Persist, row.Default = true, nil
		}
		seen[row.ID] = true
	}
	if mono > 1 {
		writeErr(w, http.StatusBadRequest, "sólo puede haber un rubro de monotributo")
		return
	}
	s.calcMu.Lock()
	defer s.calcMu.Unlock()
	b, _ := json.Marshal(req.Rows)
	if err := s.svc.Store.SetValue(r.Context(), calculatorRowsKey, string(b)); err != nil {
		s.fail(w, err)
		return
	}
	vals := map[string]float64{}
	if raw, err := s.svc.Store.GetValue(r.Context(), calculatorKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &vals)
	}
	keep := map[string]bool{}
	for _, row := range req.Rows {
		keep[row.ID] = row.Persist
	}
	for k := range vals {
		if !keep[k] {
			delete(vals, k)
		}
	}
	vb, _ := json.Marshal(vals)
	if err := s.svc.Store.SetValue(r.Context(), calculatorKey, string(vb)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": req.Rows, "values": vals})
}

// patchCalculator merges the given amounts into the saved ones: a number sets
// the key, null removes it. Only changed fields are sent, so two open pages
// do not overwrite each other's edits.
func (s *server) patchCalculator(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Values map[string]*float64 `json:"values"`
	}
	if !decode(w, r, &req) {
		return
	}
	for k, v := range req.Values {
		if k == "" || len(k) > 40 || (v != nil && (*v < 0 || *v > 1e12)) {
			writeErr(w, http.StatusBadRequest, "valor inválido: "+k)
			return
		}
	}
	s.calcMu.Lock()
	defer s.calcMu.Unlock()
	vals := map[string]float64{}
	if raw, err := s.svc.Store.GetValue(r.Context(), calculatorKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &vals)
	}
	for k, v := range req.Values {
		if v == nil {
			delete(vals, k)
		} else {
			vals[k] = *v
		}
	}
	if len(vals) > 50 {
		writeErr(w, http.StatusBadRequest, "demasiados valores")
		return
	}
	b, _ := json.Marshal(vals)
	if err := s.svc.Store.SetValue(r.Context(), calculatorKey, string(b)); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": vals})
}

func (s *server) syncInvoices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	res, err := s.svc.SyncInvoices(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) params(fetch func(context.Context) ([]arca.Param, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ps, err := fetch(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ps)
	}
}

func (s *server) cotizacion(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v, err := s.svc.Cotizacion(r.Context(), q.Get("kind"), q.Get("moneda"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moneda": q.Get("moneda"), "cotizacion": v})
}

func (s *server) pointsOfSale(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if c, err := s.svc.ARCA.FEPointsOfSale(r.Context()); err != nil {
		out["errorC"] = err.Error()
	} else {
		out["c"] = c
	}
	if e, err := s.svc.ARCA.FEXPointsOfSale(r.Context()); err != nil {
		out["errorE"] = err.Error()
	} else {
		out["e"] = e
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) listClients(w http.ResponseWriter, r *http.Request) {
	cs, err := s.svc.Store.ListClients(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cs)
}

func (s *server) saveClient(w http.ResponseWriter, r *http.Request) {
	var c store.SavedClient
	if !decode(w, r, &c) {
		return
	}
	if id, ok := pathID(r); ok {
		c.ID = id
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || (c.Kind != "AR" && c.Kind != "EXT") {
		writeErr(w, http.StatusBadRequest, "nombre y tipo (AR/EXT) son obligatorios")
		return
	}
	if err := s.svc.Store.SaveClient(r.Context(), &c); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *server) deleteClient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "id inválido")
		return
	}
	if err := s.svc.Store.DeleteClient(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) cuotas(w http.ResponseWriter, r *http.Request) {
	c, err := s.svc.Cuotas(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func validPeriod(p string) bool {
	_, err := time.Parse("2006-01", p)
	return err == nil
}

func (s *server) payCuota(w http.ResponseWriter, r *http.Request) {
	period := r.PathValue("period")
	if !validPeriod(period) {
		writeErr(w, http.StatusBadRequest, "período inválido")
		return
	}
	var body store.CuotaPayment
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	body.Period = period
	if body.PaidAt == "" {
		body.PaidAt = time.Now().Format("2006-01-02")
	}
	if body.Amount == 0 {
		if c, err := s.svc.Cuotas(r.Context()); err == nil {
			body.Amount = c.CuotaActual
		}
	}
	if err := s.svc.Store.SavePayment(r.Context(), body); err != nil {
		s.fail(w, err)
		return
	}
	s.cuotas(w, r)
}

func (s *server) unpayCuota(w http.ResponseWriter, r *http.Request) {
	period := r.PathValue("period")
	if !validPeriod(period) {
		writeErr(w, http.StatusBadRequest, "período inválido")
		return
	}
	if err := s.svc.Store.DeletePayment(r.Context(), period); err != nil {
		s.fail(w, err)
		return
	}
	s.cuotas(w, r)
}

func (s *server) listMail(w http.ResponseWriter, r *http.Request) {
	estado, _ := strconv.Atoi(r.URL.Query().Get("estado"))
	ms, err := s.svc.Store.ListMessages(r.Context(), estado)
	if err != nil {
		s.fail(w, err)
		return
	}
	for i := range ms {
		ms[i].Mensaje = "" // bodies only through /read
	}
	last, _ := s.svc.Store.GetValue(r.Context(), "last_mailbox_sync")
	writeJSON(w, http.StatusOK, map[string]any{"items": ms, "lastSync": last})
}

func (s *server) syncMail(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	n, err := s.svc.SyncMailbox(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fetched": n})
}

func (s *server) readMail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "id inválido")
		return
	}
	m, err := s.svc.ReadMessage(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.Store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request) {
	var st store.Settings
	if !decode(w, r, &st) {
		return
	}
	if st.Actividad != "bienes" {
		st.Actividad = "servicios"
	}
	if st.CuotaDesde != "" && !validPeriod(st.CuotaDesde) {
		writeErr(w, http.StatusBadRequest, "el período inicial de cuotas debe tener formato AAAA-MM")
		return
	}
	if err := s.svc.Store.SaveSettings(r.Context(), st); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *server) arcaStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out := map[string]any{"env": s.svc.ARCA.Env(), "cuit": s.svc.CUIT, "readOnly": s.ReadOnly, "tabla": s.svc.CategoryTableStatus()}
	if s.CertInfo != nil {
		out["cert"] = s.CertInfo()
	}
	if d, err := s.svc.ARCA.FEDummy(ctx); err != nil {
		out["wsfe"] = map[string]any{"error": err.Error()}
	} else {
		out["wsfe"] = d
	}
	if d, err := s.svc.ARCA.FEXDummy(ctx); err != nil {
		out["wsfex"] = map[string]any{"error": err.Error()}
	} else {
		out["wsfex"] = d
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- static

func (s *server) static() http.Handler {
	dir := s.StaticDir
	if dir == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "frontend no compilado (STATIC_DIR vacío)", http.StatusNotFound)
		})
	}
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if strings.HasPrefix(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		// SPA fallback.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeMax(w, r, v, 1<<20)
}

func decodeMax(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido: "+err.Error())
		return false
	}
	return true
}

func (s *server) fail(w http.ResponseWriter, err error) {
	var ve *app.ValidationError
	var ae *arca.ARCAError
	var sf *arca.SOAPFault
	switch {
	case errors.As(err, &ve):
		writeErr(w, http.StatusBadRequest, ve.Msg)
	case errors.Is(err, arca.ErrReadOnly):
		writeErr(w, http.StatusForbidden, err.Error())
	case app.IsNotFound(err):
		writeErr(w, http.StatusNotFound, "no encontrado")
	case errors.As(err, &ae), errors.As(err, &sf):
		s.Log.Warn("error de ARCA", "err", err)
		writeErr(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusGatewayTimeout, "ARCA tardó demasiado en responder")
	default:
		s.Log.Error("error interno", "err", err)
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}
