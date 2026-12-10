package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/monotributo"
)

// Alerts are sent between these hours (Argentina); outside them they wait.
const (
	awakeFrom = 9
	awakeTo   = 21
)

const checkEvery = 30 * time.Minute

// Keys in the store's key/value table. They remember what was already
// notified, so each alert is sent once.
const (
	keyLastAutoSync = "telegram:last_auto_sync"
	keySyncErr      = "telegram:sync_err"
	keySyncErrSent  = "telegram:sync_err_sent"
	keyImported     = "telegram:imported"
	keyTope         = "telegram:tope"
	keyBuzon        = "telegram:buzon"
)

func (b *Bot) alertLoop(ctx context.Context) {
	if !sleep(ctx, 30*time.Second) {
		return
	}
	for {
		b.tick(ctx)
		if !sleep(ctx, checkEvery) {
			return
		}
	}
}

func (b *Bot) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("telegram: panic revisando avisos", "panic", r)
		}
	}()
	now := b.cfg.now()
	if b.cfg.SyncEvery > 0 && b.syncDue(ctx, now) {
		b.autoSync(ctx, now)
	}
	if h := now.Hour(); h < awakeFrom || h >= awakeTo {
		return
	}
	for _, msg := range b.alerts(ctx, now) {
		b.broadcast(ctx, b.envTag()+msg)
	}
}

func (b *Bot) get(ctx context.Context, key string) string {
	v, err := b.svc.Store.GetValue(ctx, key)
	if err != nil {
		b.log.Warn("telegram: no pude leer el estado", "key", key, "err", err)
	}
	return v
}

func (b *Bot) set(ctx context.Context, key, value string) {
	if err := b.svc.Store.SetValue(ctx, key, value); err != nil {
		b.log.Warn("telegram: no pude guardar el estado", "key", key, "err", err)
	}
}

// once returns true the first time it is called with key.
func (b *Bot) once(ctx context.Context, key string) bool {
	if b.get(ctx, key) != "" {
		return false
	}
	b.set(ctx, key, b.cfg.now().Format(time.RFC3339))
	return true
}

func (b *Bot) syncDue(ctx context.Context, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, b.get(ctx, keyLastAutoSync))
	return err != nil || now.Sub(t) >= b.cfg.SyncEvery
}

// autoSync fetches from ARCA and records the outcome for alerts(). The
// attempt is recorded even if it fails, so a broken setup does not hit ARCA
// every half hour.
func (b *Bot) autoSync(ctx context.Context, now time.Time) {
	sctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	imported, _, err := b.sync(sctx)
	if err == errSyncRunning || ctx.Err() != nil {
		return
	}
	b.set(ctx, keyLastAutoSync, now.Format(time.RFC3339))
	if err != nil {
		b.log.Warn("telegram: sincronización automática con errores", "err", err)
		b.set(ctx, keySyncErr, err.Error())
	} else {
		b.set(ctx, keySyncErr, "")
	}
	if imported > 0 {
		prev, _ := strconv.Atoi(b.get(ctx, keyImported))
		b.set(ctx, keyImported, strconv.Itoa(prev+imported))
	}
}

// alerts returns the messages to send now and records them as sent.
func (b *Bot) alerts(ctx context.Context, now time.Time) []string {
	var out []string
	add := func(s string) {
		if s != "" {
			out = append(out, s)
		}
	}
	add(b.syncAlert(ctx))
	d, err := b.svc.GetDashboard(ctx)
	if err != nil {
		b.log.Warn("telegram: no pude armar los avisos", "err", err)
		return out
	}
	add(b.topeAlert(ctx, d.Category))
	add(b.cuotaAlerts(ctx, d))
	add(b.buzonAlert(ctx))
	add(b.recatAlert(ctx, now, d.Category))
	add(b.certAlert(ctx, now))
	return out
}

func (b *Bot) syncAlert(ctx context.Context) string {
	var parts []string
	if n, _ := strconv.Atoi(b.get(ctx, keyImported)); n > 0 {
		b.set(ctx, keyImported, "")
		parts = append(parts, fmt.Sprintf("🧾 Encontré en ARCA %d comprobante(s) emitidos fuera de la app con tus puntos de venta. Ya están en /facturas. Si no los emitiste vos, revisalo.", n))
	}
	errText, sent := b.get(ctx, keySyncErr), b.get(ctx, keySyncErrSent) != ""
	switch {
	case errText != "" && !sent:
		b.set(ctx, keySyncErrSent, "1")
		parts = append(parts, "⚠️ No pude sincronizar con ARCA: "+esc(errText)+"\n\nTe aviso cuando vuelva a funcionar.")
	case errText == "" && sent:
		b.set(ctx, keySyncErrSent, "")
		parts = append(parts, "✓ La sincronización con ARCA volvió a funcionar.")
	}
	return strings.Join(parts, "\n\n")
}

// topeAlert warns when billing crosses 80, 90, 95 and 100% of the category
// ceiling. It remembers the last level per category, so it warns again if
// billing drops (the 12-month window moves) and rises again.
func (b *Bot) topeAlert(ctx context.Context, cs app.CategoryStatus) string {
	if cs.Categoria == nil && !cs.Excluido {
		return ""
	}
	level := 0
	for _, t := range []int{80, 90, 95, 100} {
		if cs.Porcentaje >= float64(t) {
			level = t
		}
	}
	if cs.Excluido {
		level = 1000
	}
	state := cs.Letra + ":" + strconv.Itoa(level)
	prev := b.get(ctx, keyTope)
	if prev == state {
		return ""
	}
	b.set(ctx, keyTope, state)
	prevLetra, prevLevelStr, _ := strings.Cut(prev, ":")
	prevLevel, _ := strconv.Atoi(prevLevelStr)
	if level == 0 || (prevLetra == cs.Letra && level <= prevLevel) {
		return ""
	}
	switch {
	case cs.Excluido:
		return fmt.Sprintf("🚨 Lo facturado en los últimos 12 meses ($ %s) supera el tope de la categoría más alta. Consultá con tu contador: podrías quedar excluido del monotributo.", ars(cs.Facturado12m))
	case level >= 100:
		return fmt.Sprintf("🚨 Superaste el tope de la categoría <b>%s</b>: facturaste $ %s de $ %s en los últimos 12 meses. En la recategorización del %s %s.",
			esc(cs.Letra), ars(cs.Facturado12m), ars(cs.Categoria.TopeAnual), dmy(cs.Recategorizar), recatText(cs))
	default:
		return fmt.Sprintf("⚠️ Llegaste al %d%% del tope de la categoría <b>%s</b>: facturaste $ %s de $ %s en los últimos 12 meses. Te quedan $ %s.",
			level, esc(cs.Letra), ars(cs.Facturado12m), ars(cs.Categoria.TopeAnual), ars(cs.Disponible))
	}
}

func (b *Bot) cuotaAlerts(ctx context.Context, d *app.Dashboard) string {
	if d.Cuotas == nil {
		return ""
	}
	var lines []string
	for _, c := range d.Cuotas.Items {
		label := monthLabel(c.Period, false)
		switch {
		case c.Estado == "pendiente" && c.DiasRestan >= 0 && c.DiasRestan <= 3 && b.once(ctx, "telegram:cuota:"+c.Period+":aviso"):
			lines = append(lines, fmt.Sprintf("📅 La cuota de %s ($ %s) %s. Cuando la pagues, marcala con /pagada.", label, ars(c.Monto), cuotaEstado(c)))
		case c.Estado == "vencida" && b.once(ctx, "telegram:cuota:"+c.Period+":vencida"):
			lines = append(lines, fmt.Sprintf("❗ La cuota de %s venció el %s y no está marcada como pagada. Si ya la pagaste: /pagada %s", label, dmy(c.Vencimiento), c.Period))
		}
	}
	return strings.Join(lines, "\n\n")
}

// buzonAlert lists unread communications not notified yet.
func (b *Bot) buzonAlert(ctx context.Context) string {
	msgs, err := b.svc.Store.ListMessages(ctx, 1)
	if err != nil {
		b.log.Warn("telegram: no pude leer el Buzón", "err", err)
		return ""
	}
	var seen []int64
	_ = json.Unmarshal([]byte(b.get(ctx, keyBuzon)), &seen)
	var fresh []arca.VEMessage
	ids := make([]int64, 0, len(msgs))
	for _, m := range msgs {
		ids = append(ids, m.ID)
		if !slices.Contains(seen, m.ID) {
			fresh = append(fresh, m)
		}
	}
	// Keep only ids still unread: the list stays small.
	raw, _ := json.Marshal(ids)
	if string(raw) != b.get(ctx, keyBuzon) {
		b.set(ctx, keyBuzon, string(raw))
	}
	if len(fresh) == 0 {
		return ""
	}
	var sb strings.Builder
	if len(fresh) == 1 {
		sb.WriteString("📬 Tenés una comunicación nueva en el Buzón de ARCA:\n\n")
	} else {
		fmt.Fprintf(&sb, "📬 Tenés %d comunicaciones nuevas en el Buzón de ARCA:\n\n", len(fresh))
	}
	writeMessages(&sb, fresh)
	sb.WriteString("\n<i>Abrilas desde la app o desde ARCA.</i>")
	return sb.String()
}

func writeMessages(sb *strings.Builder, msgs []arca.VEMessage) {
	for i, m := range msgs {
		if i == 10 {
			fmt.Fprintf(sb, "… y %d más\n", len(msgs)-i)
			break
		}
		clip := ""
		if m.TieneAdjunto {
			clip = " 📎"
		}
		fmt.Fprintf(sb, "• <b>%s</b>%s\n  %s · %s\n", esc(m.Asunto), clip, m.FechaPub.In(arca.ArgentinaTZ).Format("02/01/2006"), esc(m.SistemaDesc))
	}
}

// recatAlert reminds of the semestral recategorization 10 days before.
func (b *Bot) recatAlert(ctx context.Context, now time.Time, cs app.CategoryStatus) string {
	r := monotributo.Recategorizacion(now)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if r.Sub(today) > 10*24*time.Hour || !b.once(ctx, "telegram:recat:"+r.Format("2006-01-02")) {
		return ""
	}
	msg := fmt.Sprintf("🗓️ El %s empieza la recategorización semestral del monotributo.", r.Format("02/01"))
	if t := recatText(cs); t != "" {
		msg += fmt.Sprintf(" Con lo facturado en los últimos 12 meses ($ %s), %s.", ars(cs.Facturado12m), t)
	}
	return msg + "\n\n<i>ARCA toma los 12 meses cerrados al último día de enero o de julio: revisalo con /estado al final del mes.</i>"
}

// certAlert warns 30, 7 and 1 days before the ARCA certificate expires.
func (b *Bot) certAlert(ctx context.Context, now time.Time) string {
	if b.cfg.CertExpiry == nil {
		return ""
	}
	exp := b.cfg.CertExpiry()
	if exp.IsZero() {
		return ""
	}
	days := int(exp.Sub(now).Hours() / 24)
	var step int
	switch {
	case exp.Before(now):
		step = 0
	case days < 1:
		step = 1
	case days < 7:
		step = 7
	case days < 30:
		step = 30
	default:
		return ""
	}
	if !b.once(ctx, fmt.Sprintf("telegram:cert:%s:%d", exp.Format("2006-01-02"), step)) {
		return ""
	}
	if step == 0 {
		return "🔑 El certificado de ARCA venció el " + exp.In(arca.ArgentinaTZ).Format("02/01/2006") + ": la app no puede conectarse hasta que generes uno nuevo (ver README)."
	}
	return fmt.Sprintf("🔑 El certificado de ARCA vence el %s. Generá uno nuevo antes (ver README) o la app va a dejar de conectarse.", exp.In(arca.ArgentinaTZ).Format("02/01/2006"))
}
