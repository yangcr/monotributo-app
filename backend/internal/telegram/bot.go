// Package telegram runs a Telegram bot that answers queries about the
// monotributo (category, invoices, cuotas, Buzón) and sends alerts.
//
// It uses long polling, so it needs no inbound connection, and only talks to
// the chats listed in Config.ChatIDs: messages from any other chat are
// ignored and logged with their id, which is how the owner finds theirs.
// It never issues vouchers nor opens Buzón communications.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"monotributo/internal/app"
	"monotributo/internal/arca"
)

// DefaultAPIURL is the Telegram Bot API.
const DefaultAPIURL = "https://api.telegram.org"

const pollTimeout = 50 * time.Second

// Config configures the bot.
type Config struct {
	Token   string
	ChatIDs []int64 // chats allowed to use the bot and that get alerts
	APIURL  string  // default DefaultAPIURL

	// SyncEvery is how often invoices and Buzón headers are fetched from ARCA
	// so that alerts are up to date. 0 disables it.
	SyncEvery time.Duration
	// CertExpiry returns the ARCA certificate expiry (zero if unknown).
	CertExpiry func() time.Time

	now func() time.Time // tests
}

// Bot is a Telegram bot bound to one app.Service.
type Bot struct {
	cfg     Config
	svc     *app.Service
	log     *slog.Logger
	tg      *client
	allowed map[int64]bool

	mu     sync.Mutex
	warned map[int64]bool // unknown chats already logged

	syncMu sync.Mutex
}

// ParseChatIDs parses a comma separated list of chat ids.
func ParseChatIDs(s string) ([]int64, error) {
	var ids []int64
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("TELEGRAM_CHAT_ID: %q no es un número", f)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// New builds the bot. It does not contact Telegram until Run.
func New(cfg Config, svc *app.Service, log *slog.Logger) (*Bot, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("falta TELEGRAM_BOT_TOKEN")
	}
	if cfg.APIURL == "" {
		cfg.APIURL = DefaultAPIURL
	}
	if cfg.now == nil {
		cfg.now = func() time.Time { return time.Now().In(arca.ArgentinaTZ) }
	}
	b := &Bot{cfg: cfg, svc: svc, log: log.With("component", "telegram"), tg: newClient(cfg.APIURL, cfg.Token),
		allowed: map[int64]bool{}, warned: map[int64]bool{}}
	for _, id := range cfg.ChatIDs {
		b.allowed[id] = true
	}
	return b, nil
}

// Run connects to Telegram and serves until ctx ends.
func (b *Bot) Run(ctx context.Context) {
	backoff := 5 * time.Second
	var me *user
	for {
		var err error
		if me, err = b.tg.getMe(ctx); err == nil {
			break
		}
		if ctx.Err() != nil {
			return
		}
		if unauthorized(err) {
			b.log.Error("TELEGRAM_BOT_TOKEN inválido o revocado: el bot queda desactivado")
			return
		}
		b.log.Warn("no pude conectar con Telegram, reintento", "err", err)
		if !sleep(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, 5*time.Minute)
	}
	b.log.Info("bot de Telegram conectado", "bot", "@"+me.Username, "chats", len(b.allowed))
	if err := b.tg.setCommands(ctx); err != nil {
		b.log.Warn("no pude registrar los comandos del bot", "err", err)
	}
	if len(b.allowed) == 0 {
		b.log.Warn("TELEGRAM_CHAT_ID vacío: mandale /start al bot, copiá tu id de este log a TELEGRAM_CHAT_ID y reiniciá")
	} else {
		go b.alertLoop(ctx)
	}
	b.poll(ctx)
}

func (b *Bot) poll(ctx context.Context) {
	var offset int64
	backoff := time.Second
	for ctx.Err() == nil {
		ups, err := b.tg.getUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ae *apiError
			if errors.As(err, &ae) && ae.RetryAfter > 0 {
				backoff = time.Duration(ae.RetryAfter) * time.Second
			}
			b.log.Warn("telegram: error leyendo mensajes", "err", err)
			if !sleep(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		backoff = time.Second
		for _, u := range ups {
			offset = u.UpdateID + 1
			b.handleUpdate(ctx, u)
		}
	}
}

func (b *Bot) handleUpdate(ctx context.Context, u update) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("telegram: panic atendiendo un mensaje", "panic", r)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	switch {
	case u.Message != nil:
		m := u.Message
		if !b.authorized(m.Chat.ID, m.From) {
			return
		}
		r := b.command(ctx, m.Text)
		if err := b.tg.send(ctx, m.Chat.ID, r.text, r.kb); err != nil {
			b.log.Warn("telegram: no pude responder", "err", err)
		}
	case u.CallbackQuery != nil:
		q := u.CallbackQuery
		if q.Message == nil || !b.authorized(q.Message.Chat.ID, &q.From) {
			return
		}
		text, toast := b.callback(ctx, q.Data)
		_ = b.tg.answerCallback(ctx, q.ID, toast)
		if err := b.tg.edit(ctx, q.Message.Chat.ID, q.Message.MessageID, text); err != nil {
			b.log.Warn("telegram: no pude editar el mensaje", "err", err)
		}
	}
}

func (b *Bot) authorized(chatID int64, from *user) bool {
	if b.allowed[chatID] {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.warned[chatID] {
		b.warned[chatID] = true
		attrs := []any{"chat_id", chatID}
		if from != nil {
			attrs = append(attrs, "usuario", from.Username, "nombre", from.FirstName)
		}
		b.log.Warn("telegram: mensaje de un chat no autorizado, lo ignoro (si es tuyo, agregá el id a TELEGRAM_CHAT_ID)", attrs...)
	}
	return false
}

// broadcast sends text to every allowed chat.
func (b *Bot) broadcast(ctx context.Context, text string) {
	for id := range b.allowed {
		if err := b.tg.send(ctx, id, text, nil); err != nil {
			b.log.Warn("telegram: no pude enviar un aviso", "chat_id", id, "err", err)
		}
	}
}

// envTag marks messages that do not come from production.
func (b *Bot) envTag() string {
	switch b.svc.ARCA.Env() {
	case arca.EnvMock:
		return "<i>[simulación]</i>\n"
	case arca.EnvHomo:
		return "<i>[homologación]</i>\n"
	}
	return ""
}

// sync fetches invoices and Buzón headers from ARCA. It never opens
// communications (that would mark them as read).
func (b *Bot) sync(ctx context.Context) (imported int, mail int, err error) {
	if !b.syncMu.TryLock() {
		return 0, 0, errSyncRunning
	}
	defer b.syncMu.Unlock()
	var errs []string
	res, ierr := b.svc.SyncInvoices(ctx)
	switch {
	case ierr != nil:
		errs = append(errs, "facturas: "+ierr.Error())
	default:
		imported = res.Imported
		if len(res.Errors) > 0 {
			errs = append(errs, "facturas: "+res.Errors[0])
		}
	}
	mail, merr := b.svc.SyncMailbox(ctx)
	if merr != nil {
		errs = append(errs, "Buzón: "+merr.Error())
	}
	if len(errs) > 0 {
		err = errors.New(strings.Join(errs, "; "))
	}
	return imported, mail, err
}

var errSyncRunning = errors.New("ya hay una sincronización en curso")

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// ---------------------------------------------------------------- formatting

func esc(s string) string { return html.EscapeString(s) }

// ars formats an amount as "1.234.567" (no decimals).
func ars(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(int64(v+0.5), 10)
	var out strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out.WriteByte('.')
		}
		out.WriteRune(c)
	}
	if neg {
		return "-" + out.String()
	}
	return out.String()
}

// money formats an amount in its currency, with decimals for foreign ones.
func money(v float64, moneda string) string {
	switch moneda {
	case "", "PES":
		return "$ " + ars(v)
	case "DOL":
		moneda = "US$"
	case "060":
		moneda = "€"
	}
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	n := int64(math.Round(v * 100))
	return fmt.Sprintf("%s %s%s,%02d", moneda, sign, ars(float64(n/100)), n%100)
}

func pct(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1) + "%"
}

// dmy turns "2026-11-20" into "20/11/2026".
func dmy(iso string) string {
	if len(iso) < 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7] + "/" + iso[0:4]
}

var meses = []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// monthLabel turns "2026-12" into "diciembre 2026" (short: "dic 2026").
func monthLabel(period string, short bool) string {
	t, err := time.Parse("2006-01", period)
	if err != nil {
		return period
	}
	m := meses[t.Month()-1]
	if short {
		m = m[:3]
	}
	return fmt.Sprintf("%s %d", m, t.Year())
}

// ago formats an RFC 3339 timestamp as "dd/mm hh:mm" in Argentina.
func ago(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return "nunca"
	}
	return t.In(arca.ArgentinaTZ).Format("02/01 15:04")
}
