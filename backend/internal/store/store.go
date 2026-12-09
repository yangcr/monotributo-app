// Package store persists the app state in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"monotributo/internal/arca"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("no encontrado")

// Store wraps the database. Rows that depend on ARCA data carry the
// environment they came from, so mock/homo/prod data never mix.
type Store struct {
	db  *sql.DB
	env arca.Env
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS arca_tickets (
	env        TEXT NOT NULL,
	service    TEXT NOT NULL,
	token      TEXT NOT NULL,
	sign       TEXT NOT NULL,
	expires_at TIMESTAMP NOT NULL,
	PRIMARY KEY (env, service)
);
CREATE TABLE IF NOT EXISTS invoices (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	env            TEXT NOT NULL,
	source         TEXT NOT NULL,          -- app | arca | pdf
	kind           TEXT NOT NULL,          -- C | E
	cbte_tipo      INTEGER NOT NULL,
	pto_vta        INTEGER NOT NULL,
	nro            INTEGER NOT NULL,
	fecha          TEXT NOT NULL,          -- YYYY-MM-DD
	concepto       INTEGER NOT NULL DEFAULT 0,
	doc_tipo       INTEGER NOT NULL DEFAULT 0,
	doc_nro        INTEGER NOT NULL DEFAULT 0,
	cond_iva       INTEGER NOT NULL DEFAULT 0,
	cliente        TEXT NOT NULL DEFAULT '',
	domicilio      TEXT NOT NULL DEFAULT '',
	pais_dst       INTEGER NOT NULL DEFAULT 0,
	pais_desc      TEXT NOT NULL DEFAULT '',
	cuit_pais      INTEGER NOT NULL DEFAULT 0,
	id_impositivo  TEXT NOT NULL DEFAULT '',
	idioma         INTEGER NOT NULL DEFAULT 0,
	descripcion    TEXT NOT NULL DEFAULT '',
	moneda         TEXT NOT NULL DEFAULT 'PES',
	cotizacion     REAL NOT NULL DEFAULT 1,
	total          REAL NOT NULL,
	serv_desde     TEXT NOT NULL DEFAULT '',
	serv_hasta     TEXT NOT NULL DEFAULT '',
	vto_pago       TEXT NOT NULL DEFAULT '',
	cae            TEXT NOT NULL DEFAULT '',
	cae_vto        TEXT NOT NULL DEFAULT '',
	assoc_id       INTEGER,
	observaciones  TEXT NOT NULL DEFAULT '',
	created_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE (env, cbte_tipo, pto_vta, nro)
);
CREATE INDEX IF NOT EXISTS invoices_fecha ON invoices (env, fecha);
CREATE TABLE IF NOT EXISTS clients (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	name          TEXT NOT NULL,
	kind          TEXT NOT NULL,           -- AR | EXT
	doc_tipo      INTEGER NOT NULL DEFAULT 99,
	doc_nro       INTEGER NOT NULL DEFAULT 0,
	cond_iva      INTEGER NOT NULL DEFAULT 5,
	domicilio     TEXT NOT NULL DEFAULT '',
	pais_dst      INTEGER NOT NULL DEFAULT 0,
	cuit_pais     INTEGER NOT NULL DEFAULT 0,
	id_impositivo TEXT NOT NULL DEFAULT '',
	moneda        TEXT NOT NULL DEFAULT 'PES',
	idioma        INTEGER NOT NULL DEFAULT 1,
	descripcion   TEXT NOT NULL DEFAULT '',
	last_used_at  TIMESTAMP,
	created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS padron_cache (
	env        TEXT NOT NULL,
	cuit       INTEGER NOT NULL,
	data       TEXT NOT NULL,
	fetched_at TIMESTAMP NOT NULL,
	PRIMARY KEY (env, cuit)
);
CREATE TABLE IF NOT EXISTS mailbox (
	env           TEXT NOT NULL,
	id            INTEGER NOT NULL,
	fecha_pub     TIMESTAMP NOT NULL,
	fecha_vto     TEXT NOT NULL DEFAULT '',
	sistema       INTEGER NOT NULL DEFAULT 0,
	sistema_desc  TEXT NOT NULL DEFAULT '',
	estado        INTEGER NOT NULL DEFAULT 1,
	asunto        TEXT NOT NULL DEFAULT '',
	prioridad     INTEGER NOT NULL DEFAULT 0,
	tiene_adjunto INTEGER NOT NULL DEFAULT 0,
	mensaje       TEXT,
	adjuntos      TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (env, id)
);
CREATE TABLE IF NOT EXISTS cuota_payments (
	period  TEXT PRIMARY KEY,               -- YYYY-MM
	paid_at TEXT NOT NULL,
	amount  REAL NOT NULL,
	note    TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sessions (
	token      TEXT PRIMARY KEY,
	expires_at TIMESTAMP NOT NULL
);
`

// Open opens (and migrates) the database at path.
func Open(path string, env arca.Env) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("migración: %w", err)
	}
	return &Store{db: db, env: env}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// ---------------------------------------------------------------- settings

// Settings are user-editable preferences.
type Settings struct {
	RazonSocial     string `json:"razonSocial"`
	DomicilioCom    string `json:"domicilioComercial"`
	IngresosBrutos  string `json:"ingresosBrutos"`
	InicioActividad string `json:"inicioActividades"`
	PtoVtaC         int    `json:"ptoVtaC"`
	PtoVtaE         int    `json:"ptoVtaE"`
	Actividad       string `json:"actividad"` // servicios | bienes
	CategoriaManual string `json:"categoriaManual"`
	CuotaDesde      string `json:"cuotaDesde"` // YYYY-MM: first period to track
}

// GetSettings loads the settings, with defaults.
func (s *Store) GetSettings(ctx context.Context) (Settings, error) {
	st := Settings{Actividad: "servicios"}
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'settings'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	err = json.Unmarshal([]byte(raw), &st)
	return st, err
}

// SaveSettings stores the settings.
func (s *Store) SaveSettings(ctx context.Context, st Settings) error {
	raw, _ := json.Marshal(st)
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('settings', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(raw))
	return err
}

// GetValue reads a raw key.
func (s *Store) GetValue(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetValue writes a raw key.
func (s *Store) SetValue(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ---------------------------------------------------------------- tickets

// LoadTicket implements arca.TicketStore.
func (s *Store) LoadTicket(ctx context.Context, env arca.Env, service string) (*arca.Ticket, error) {
	var t arca.Ticket
	err := s.db.QueryRowContext(ctx, `SELECT token, sign, expires_at FROM arca_tickets WHERE env = ? AND service = ?`, env, service).
		Scan(&t.Token, &t.Sign, &t.Expiration)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// SaveTicket implements arca.TicketStore.
func (s *Store) SaveTicket(ctx context.Context, env arca.Env, service string, t *arca.Ticket) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO arca_tickets (env, service, token, sign, expires_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(env, service) DO UPDATE SET token = excluded.token, sign = excluded.sign, expires_at = excluded.expires_at`,
		env, service, t.Token, t.Sign, t.Expiration)
	return err
}

// ---------------------------------------------------------------- sessions

// CreateSession stores a session token.
func (s *Store) CreateSession(ctx context.Context, token string, exp time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token, expires_at) VALUES (?, ?)`, token, exp)
	return err
}

// SessionValid reports whether token exists and has not expired.
func (s *Store) SessionValid(ctx context.Context, token string) bool {
	var exp time.Time
	if err := s.db.QueryRowContext(ctx, `SELECT expires_at FROM sessions WHERE token = ?`, token).Scan(&exp); err != nil {
		return false
	}
	return time.Now().Before(exp)
}

// DeleteSession removes a session (and expired ones).
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ? OR expires_at < ?`, token, time.Now())
	return err
}

// ---------------------------------------------------------------- invoices

// Invoice is a stored voucher.
type Invoice struct {
	ID            int64   `json:"id"`
	Source        string  `json:"source"`
	Kind          string  `json:"kind"`
	CbteTipo      int     `json:"cbteTipo"`
	PtoVta        int     `json:"ptoVta"`
	Nro           int64   `json:"nro"`
	Fecha         string  `json:"fecha"`
	Concepto      int     `json:"concepto"`
	DocTipo       int     `json:"docTipo"`
	DocNro        int64   `json:"docNro"`
	CondIVA       int     `json:"condIva"`
	Cliente       string  `json:"cliente"`
	Domicilio     string  `json:"domicilio"`
	PaisDst       int     `json:"paisDst"`
	PaisDesc      string  `json:"paisDesc"`
	CuitPais      int64   `json:"cuitPais"`
	IDImpositivo  string  `json:"idImpositivo"`
	Idioma        int     `json:"idioma"`
	Descripcion   string  `json:"descripcion"`
	Moneda        string  `json:"moneda"`
	Cotizacion    float64 `json:"cotizacion"`
	Total         float64 `json:"total"`
	TotalARS      float64 `json:"totalArs"`
	ServDesde     string  `json:"servDesde"`
	ServHasta     string  `json:"servHasta"`
	VtoPago       string  `json:"vtoPago"`
	CAE           string  `json:"cae"`
	CAEVto        string  `json:"caeVto"`
	AssocID       *int64  `json:"assocId,omitempty"`
	Observaciones string  `json:"observaciones"`
	CreatedAt     string  `json:"createdAt"`
}

// IsCredit reports whether the voucher is a credit note (subtracts income).
func (i *Invoice) IsCredit() bool {
	return i.CbteTipo == arca.CbteNotaCreditoC || i.CbteTipo == arca.CbteNotaCreditoE
}

const invoiceCols = `id, source, kind, cbte_tipo, pto_vta, nro, fecha, concepto, doc_tipo, doc_nro, cond_iva, cliente, domicilio,
	pais_dst, pais_desc, cuit_pais, id_impositivo, idioma, descripcion, moneda, cotizacion, total, serv_desde, serv_hasta,
	vto_pago, cae, cae_vto, assoc_id, observaciones, created_at`

func scanInvoice(row interface{ Scan(...any) error }) (*Invoice, error) {
	var i Invoice
	var created time.Time
	err := row.Scan(&i.ID, &i.Source, &i.Kind, &i.CbteTipo, &i.PtoVta, &i.Nro, &i.Fecha, &i.Concepto, &i.DocTipo, &i.DocNro,
		&i.CondIVA, &i.Cliente, &i.Domicilio, &i.PaisDst, &i.PaisDesc, &i.CuitPais, &i.IDImpositivo, &i.Idioma, &i.Descripcion,
		&i.Moneda, &i.Cotizacion, &i.Total, &i.ServDesde, &i.ServHasta, &i.VtoPago, &i.CAE, &i.CAEVto, &i.AssocID,
		&i.Observaciones, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	i.CreatedAt = created.Format(time.RFC3339)
	i.TotalARS = i.Total * i.Cotizacion
	if i.Cotizacion == 0 {
		i.TotalARS = i.Total
	}
	return &i, nil
}

// InsertInvoice stores a voucher. Existing (env, tipo, pto, nro) rows are kept.
func (s *Store) InsertInvoice(ctx context.Context, i *Invoice) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO invoices (env, source, kind, cbte_tipo, pto_vta, nro, fecha, concepto, doc_tipo,
		doc_nro, cond_iva, cliente, domicilio, pais_dst, pais_desc, cuit_pais, id_impositivo, idioma, descripcion, moneda,
		cotizacion, total, serv_desde, serv_hasta, vto_pago, cae, cae_vto, assoc_id, observaciones)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(env, cbte_tipo, pto_vta, nro) DO NOTHING`,
		s.env, i.Source, i.Kind, i.CbteTipo, i.PtoVta, i.Nro, i.Fecha, i.Concepto, i.DocTipo, i.DocNro, i.CondIVA, i.Cliente,
		i.Domicilio, i.PaisDst, i.PaisDesc, i.CuitPais, i.IDImpositivo, i.Idioma, i.Descripcion, i.Moneda, i.Cotizacion,
		i.Total, i.ServDesde, i.ServHasta, i.VtoPago, i.CAE, i.CAEVto, i.AssocID, i.Observaciones)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetInvoice loads one voucher.
func (s *Store) GetInvoice(ctx context.Context, id int64) (*Invoice, error) {
	return scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE env = ? AND id = ?`, s.env, id))
}

// InvoiceFilter filters ListInvoices.
type InvoiceFilter struct {
	Desde, Hasta string // YYYY-MM-DD inclusive
	Kind         string
	Query        string
	Limit        int
}

// ListInvoices returns vouchers, newest first.
func (s *Store) ListInvoices(ctx context.Context, f InvoiceFilter) ([]*Invoice, error) {
	q := `SELECT ` + invoiceCols + ` FROM invoices WHERE env = ?`
	args := []any{s.env}
	if f.Desde != "" {
		q += ` AND fecha >= ?`
		args = append(args, f.Desde)
	}
	if f.Hasta != "" {
		q += ` AND fecha <= ?`
		args = append(args, f.Hasta)
	}
	if f.Kind != "" {
		q += ` AND kind = ?`
		args = append(args, f.Kind)
	}
	if f.Query != "" {
		q += ` AND (cliente LIKE ? OR descripcion LIKE ? OR CAST(nro AS TEXT) = ?)`
		like := "%" + strings.TrimSpace(f.Query) + "%"
		args = append(args, like, like, strings.TrimSpace(f.Query))
	}
	q += ` ORDER BY fecha DESC, id DESC`
	if f.Limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, f.Limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Invoice{}
	for rows.Next() {
		i, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// LatestForReceptor returns the most recent invoice of kind with a known
// client name for a receptor: doc_nro for class C, cuit_pais for class E.
func (s *Store) LatestForReceptor(ctx context.Context, kind string, doc int64) (*Invoice, error) {
	col := "doc_nro"
	if kind == "E" {
		col = "cuit_pais"
	}
	row := s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE env = ? AND kind = ? AND `+col+` = ? AND cliente != '' ORDER BY fecha DESC, id DESC LIMIT 1`, s.env, kind, doc)
	return scanInvoice(row)
}

// HasCreditFor reports whether a credit note references invoice id.
func (s *Store) HasCreditFor(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invoices WHERE env = ? AND assoc_id = ?`, s.env, id).Scan(&n)
	return n > 0, err
}

// FindInvoice finds a voucher by its fiscal key.
func (s *Store) FindInvoice(ctx context.Context, tipo, pto int, nro int64) (*Invoice, error) {
	return scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE env = ? AND cbte_tipo = ? AND pto_vta = ? AND nro = ?`,
		s.env, tipo, pto, nro))
}

// MaxNro returns the highest stored number for tipo/pto.
func (s *Store) MaxNro(ctx context.Context, tipo, pto int) (int64, error) {
	var n sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(nro) FROM invoices WHERE env = ? AND cbte_tipo = ? AND pto_vta = ?`, s.env, tipo, pto).Scan(&n)
	return n.Int64, err
}

// ---------------------------------------------------------------- clients

// SavedClient is a frequent receptor.
type SavedClient struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	DocTipo      int     `json:"docTipo"`
	DocNro       int64   `json:"docNro"`
	CondIVA      int     `json:"condIva"`
	Domicilio    string  `json:"domicilio"`
	PaisDst      int     `json:"paisDst"`
	CuitPais     int64   `json:"cuitPais"`
	IDImpositivo string  `json:"idImpositivo"`
	Moneda       string  `json:"moneda"`
	Idioma       int     `json:"idioma"`
	Descripcion  string  `json:"descripcion"`
	LastUsedAt   *string `json:"lastUsedAt"`
}

// ListClients returns saved clients, most recently used first.
func (s *Store) ListClients(ctx context.Context) ([]SavedClient, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, doc_tipo, doc_nro, cond_iva, domicilio, pais_dst, cuit_pais,
		id_impositivo, moneda, idioma, descripcion, last_used_at FROM clients ORDER BY last_used_at IS NULL, last_used_at DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SavedClient{}
	for rows.Next() {
		var c SavedClient
		var last sql.NullTime
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.DocTipo, &c.DocNro, &c.CondIVA, &c.Domicilio, &c.PaisDst, &c.CuitPais,
			&c.IDImpositivo, &c.Moneda, &c.Idioma, &c.Descripcion, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			v := last.Time.Format(time.RFC3339)
			c.LastUsedAt = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveClient inserts or updates (when ID != 0) a client.
func (s *Store) SaveClient(ctx context.Context, c *SavedClient) error {
	if c.ID == 0 {
		res, err := s.db.ExecContext(ctx, `INSERT INTO clients (name, kind, doc_tipo, doc_nro, cond_iva, domicilio, pais_dst, cuit_pais,
			id_impositivo, moneda, idioma, descripcion) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.Name, c.Kind, c.DocTipo, c.DocNro, c.CondIVA, c.Domicilio, c.PaisDst, c.CuitPais, c.IDImpositivo, c.Moneda, c.Idioma, c.Descripcion)
		if err != nil {
			return err
		}
		c.ID, err = res.LastInsertId()
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE clients SET name=?, kind=?, doc_tipo=?, doc_nro=?, cond_iva=?, domicilio=?, pais_dst=?,
		cuit_pais=?, id_impositivo=?, moneda=?, idioma=?, descripcion=? WHERE id=?`,
		c.Name, c.Kind, c.DocTipo, c.DocNro, c.CondIVA, c.Domicilio, c.PaisDst, c.CuitPais, c.IDImpositivo, c.Moneda, c.Idioma, c.Descripcion, c.ID)
	return err
}

// TouchClient updates last_used_at.
func (s *Store) TouchClient(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE clients SET last_used_at = ? WHERE id = ?`, time.Now(), id)
	return err
}

// DeleteClient removes a client.
func (s *Store) DeleteClient(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM clients WHERE id = ?`, id)
	return err
}

// ---------------------------------------------------------------- padrón cache

// GetPadron returns the cached padrón data.
func (s *Store) GetPadron(ctx context.Context, cuit int64) (*arca.Persona, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM padron_cache WHERE env = ? AND cuit = ?`, s.env, cuit).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var p arca.Persona
	return &p, json.Unmarshal([]byte(raw), &p)
}

// SavePadron caches padrón data.
func (s *Store) SavePadron(ctx context.Context, p *arca.Persona) error {
	raw, _ := json.Marshal(p)
	_, err := s.db.ExecContext(ctx, `INSERT INTO padron_cache (env, cuit, data, fetched_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(env, cuit) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at`, s.env, p.CUIT, string(raw), p.FetchedAt)
	return err
}

// ---------------------------------------------------------------- mailbox

// UpsertMessage stores a communication header, keeping a previously read body.
func (s *Store) UpsertMessage(ctx context.Context, m *arca.VEMessage) error {
	var body any
	if m.Mensaje != "" {
		body = m.Mensaje
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO mailbox (env, id, fecha_pub, fecha_vto, sistema, sistema_desc, estado, asunto, prioridad, tiene_adjunto, mensaje, adjuntos)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(env, id) DO UPDATE SET estado = excluded.estado, asunto = excluded.asunto,
			mensaje = COALESCE(excluded.mensaje, mailbox.mensaje),
			adjuntos = CASE WHEN excluded.adjuntos = '' THEN mailbox.adjuntos ELSE excluded.adjuntos END`,
		s.env, m.ID, m.FechaPub, m.FechaVto, m.Sistema, m.SistemaDesc, m.Estado, m.Asunto, m.Prioridad, m.TieneAdjunto, body, strings.Join(m.Adjuntos, "\n"))
	return err
}

// ListMessages returns stored communications, newest first.
func (s *Store) ListMessages(ctx context.Context, estado int) ([]arca.VEMessage, error) {
	q := `SELECT id, fecha_pub, fecha_vto, sistema, sistema_desc, estado, asunto, prioridad, tiene_adjunto, COALESCE(mensaje, ''), adjuntos
		FROM mailbox WHERE env = ?`
	args := []any{s.env}
	if estado != 0 {
		q += ` AND estado = ?`
		args = append(args, estado)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY fecha_pub DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []arca.VEMessage{}
	for rows.Next() {
		var m arca.VEMessage
		var adj string
		if err := rows.Scan(&m.ID, &m.FechaPub, &m.FechaVto, &m.Sistema, &m.SistemaDesc, &m.Estado, &m.Asunto, &m.Prioridad, &m.TieneAdjunto, &m.Mensaje, &adj); err != nil {
			return nil, err
		}
		if adj != "" {
			m.Adjuntos = strings.Split(adj, "\n")
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetMessage returns one stored communication.
func (s *Store) GetMessage(ctx context.Context, id int64) (*arca.VEMessage, error) {
	var m arca.VEMessage
	var adj string
	err := s.db.QueryRowContext(ctx, `SELECT id, fecha_pub, fecha_vto, sistema, sistema_desc, estado, asunto, prioridad, tiene_adjunto, COALESCE(mensaje, ''), adjuntos
		FROM mailbox WHERE env = ? AND id = ?`, s.env, id).
		Scan(&m.ID, &m.FechaPub, &m.FechaVto, &m.Sistema, &m.SistemaDesc, &m.Estado, &m.Asunto, &m.Prioridad, &m.TieneAdjunto, &m.Mensaje, &adj)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if adj != "" {
		m.Adjuntos = strings.Split(adj, "\n")
	}
	return &m, err
}

// ---------------------------------------------------------------- cuota payments

// CuotaPayment records that the user paid a monthly cuota.
type CuotaPayment struct {
	Period string  `json:"period"`
	PaidAt string  `json:"paidAt"`
	Amount float64 `json:"amount"`
	Note   string  `json:"note"`
}

// ListPayments returns all recorded payments keyed by period.
func (s *Store) ListPayments(ctx context.Context) (map[string]CuotaPayment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT period, paid_at, amount, note FROM cuota_payments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CuotaPayment{}
	for rows.Next() {
		var p CuotaPayment
		if err := rows.Scan(&p.Period, &p.PaidAt, &p.Amount, &p.Note); err != nil {
			return nil, err
		}
		out[p.Period] = p
	}
	return out, rows.Err()
}

// SavePayment records a payment.
func (s *Store) SavePayment(ctx context.Context, p CuotaPayment) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO cuota_payments (period, paid_at, amount, note) VALUES (?,?,?,?)
		ON CONFLICT(period) DO UPDATE SET paid_at = excluded.paid_at, amount = excluded.amount, note = excluded.note`,
		p.Period, p.PaidAt, p.Amount, p.Note)
	return err
}

// DeletePayment removes a payment record.
func (s *Store) DeletePayment(ctx context.Context, period string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM cuota_payments WHERE period = ?`, period)
	return err
}
