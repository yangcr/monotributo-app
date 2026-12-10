package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/store"
)

type reply struct {
	text string
	kb   *keyboard
}

var commands = []struct{ name, desc string }{
	{"estado", "Categoría, tope y lo facturado"},
	{"facturas", "Últimos comprobantes"},
	{"meses", "Facturación de los últimos 12 meses"},
	{"cuotas", "Cuotas del monotributo"},
	{"pagada", "Marcar como pagada una cuota"},
	{"buzon", "Comunicaciones sin leer del Buzón"},
	{"sincronizar", "Traer facturas y Buzón desde ARCA"},
	{"ayuda", "Qué puede hacer el bot"},
}

func helpText() string {
	var sb strings.Builder
	sb.WriteString("Consultas de tu monotributo:\n\n")
	for _, c := range commands {
		fmt.Fprintf(&sb, "/%s: %s\n", c.name, c.desc)
	}
	sb.WriteString("\nTambién te aviso cuando te acercás al tope de tu categoría, cuando vence una cuota, cuando llega algo al Buzón y antes de la recategorización.\n\n")
	sb.WriteString("<i>El bot no emite facturas ni abre comunicaciones del Buzón: para eso usá la app.</i>")
	return sb.String()
}

// command answers a text message.
func (b *Bot) command(ctx context.Context, text string) reply {
	fields := strings.Fields(text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return reply{text: "No entiendo mensajes libres todavía. Probá /ayuda."}
	}
	name := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if i := strings.IndexByte(name, '@'); i >= 0 {
		name = name[:i]
	}
	args := fields[1:]
	var (
		out string
		kb  *keyboard
		err error
	)
	switch name {
	case "start", "ayuda", "help":
		out = helpText()
	case "estado":
		out, err = b.cmdEstado(ctx)
	case "facturas":
		out, err = b.cmdFacturas(ctx, args)
	case "meses":
		out, err = b.cmdMeses(ctx)
	case "cuotas":
		out, err = b.cmdCuotas(ctx)
	case "pagada":
		out, kb, err = b.cmdPagada(ctx, args)
	case "buzon", "buzón":
		out, err = b.cmdBuzon(ctx)
	case "sincronizar", "sync":
		out, err = b.cmdSincronizar(ctx)
	default:
		out = "No conozco ese comando. Probá /ayuda."
	}
	if err != nil {
		b.log.Warn("telegram: error en un comando", "cmd", name, "err", err)
		out = "No pude completar la consulta: " + esc(err.Error())
	}
	return reply{text: b.envTag() + out, kb: kb}
}

func (b *Bot) cmdEstado(ctx context.Context) (string, error) {
	d, err := b.svc.GetDashboard(ctx)
	if err != nil {
		return "", err
	}
	cs := d.Category
	var sb strings.Builder
	if cs.Categoria != nil {
		fuente := ""
		if cs.Fuente == "manual" {
			fuente = " (cargada a mano)"
		}
		fmt.Fprintf(&sb, "<b>Categoría %s</b>%s\n", esc(cs.Letra), fuente)
		fmt.Fprintf(&sb, "Facturado en 12 meses: <b>$ %s</b> de $ %s (%s)\n", ars(cs.Facturado12m), ars(cs.Categoria.TopeAnual), pct(cs.Porcentaje))
		if cs.Disponible >= 0 {
			fmt.Fprintf(&sb, "Te quedan: $ %s\n", ars(cs.Disponible))
		} else {
			fmt.Fprintf(&sb, "Te pasaste por: $ %s\n", ars(-cs.Disponible))
		}
	} else {
		sb.WriteString("<b>No conozco tu categoría</b>: configurala en la app.\n")
		fmt.Fprintf(&sb, "Facturado en 12 meses: <b>$ %s</b>\n", ars(cs.Facturado12m))
	}
	if n := len(d.Months); n > 0 {
		fmt.Fprintf(&sb, "Este mes: $ %s\n", ars(d.Months[n-1].Total))
	}
	switch {
	case cs.Excluido:
		sb.WriteString("⚠️ Lo facturado supera la categoría más alta.\n")
	case cs.Sugerida != "" && cs.Sugerida != cs.Letra:
		fmt.Fprintf(&sb, "Según lo facturado te corresponde la <b>%s</b>.\n", esc(cs.Sugerida))
	}
	fmt.Fprintf(&sb, "Próxima recategorización: %s\n", dmy(cs.Recategorizar))
	if c := d.Cuotas; c != nil {
		if len(c.Items) > 0 {
			q := c.Items[0] // current month
			fmt.Fprintf(&sb, "\nCuota de %s: $ %s, %s\n", monthLabel(q.Period, false), ars(q.Monto), cuotaEstado(q))
		}
		if c.Vencidas > 0 {
			fmt.Fprintf(&sb, "Cuotas vencidas sin marcar: %d ($ %s)\n", c.Vencidas, ars(c.Adeudado))
		}
	}
	fmt.Fprintf(&sb, "Buzón: %d sin leer\n", d.UnreadMail)
	fmt.Fprintf(&sb, "\n<i>Facturas sincronizadas: %s</i>", ago(d.LastSync))
	return sb.String(), nil
}

func cuotaEstado(c app.Cuota) string {
	switch {
	case c.Estado == "pagada":
		return "pagada"
	case c.Estado == "vencida":
		return "venció el " + dmy(c.Vencimiento)
	case c.DiasRestan == 0:
		return "vence hoy"
	case c.DiasRestan == 1:
		return "vence mañana"
	default:
		return fmt.Sprintf("vence el %s (en %d días)", dmy(c.Vencimiento)[:5], c.DiasRestan)
	}
}

func invoiceLabel(i *store.Invoice) string {
	kind := "Fact."
	if i.IsCredit() {
		kind = "NC"
	}
	return fmt.Sprintf("%s %s %05d-%08d", kind, i.Kind, i.PtoVta, i.Nro)
}

func (b *Bot) cmdFacturas(ctx context.Context, args []string) (string, error) {
	n := 10
	if len(args) > 0 {
		if v, err := strconv.Atoi(args[0]); err == nil && v > 0 {
			n = min(v, 30)
		}
	}
	invs, err := b.svc.Store.ListInvoices(ctx, store.InvoiceFilter{Limit: n})
	if err != nil {
		return "", err
	}
	if len(invs) == 0 {
		return "No hay comprobantes guardados. Probá /sincronizar.", nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>Últimos %d comprobantes</b>\n\n", len(invs))
	for _, i := range invs {
		cliente := strings.TrimSpace(i.Cliente)
		switch {
		case cliente != "":
		case i.Kind == "C" && (i.DocTipo == arca.DocConsumidorFinal || i.DocTipo == 0):
			cliente = "Consumidor final"
		case i.DocTipo == arca.DocCUIT:
			cliente = "CUIT " + strconv.FormatInt(i.DocNro, 10)
		default:
			cliente = "Doc. " + strconv.FormatInt(i.DocNro, 10)
		}
		amount := money(i.Total, i.Moneda)
		if i.IsCredit() {
			amount = "−" + amount
		}
		fmt.Fprintf(&sb, "<code>%s</code> %s\n%s · <b>%s</b>\n\n", dmy(i.Fecha)[:5], invoiceLabel(i), esc(cliente), esc(amount))
	}
	sb.WriteString("<i>Para ver uno completo o anularlo, usá la app.</i>")
	return sb.String(), nil
}

func (b *Bot) cmdMeses(ctx context.Context) (string, error) {
	months, total, _, _, err := b.svc.Billing(ctx)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("<b>Facturación de los últimos 12 meses</b>\n\n<pre>")
	for _, m := range months {
		fmt.Fprintf(&sb, "%-8s %14s\n", monthLabel(m.Month, true), "$ "+ars(m.Total))
	}
	fmt.Fprintf(&sb, "%-8s %14s</pre>", "Total", "$ "+ars(total))
	return sb.String(), nil
}

func (b *Bot) cmdCuotas(ctx context.Context) (string, error) {
	c, err := b.svc.Cuotas(ctx)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	if c.Categoria != "" {
		fmt.Fprintf(&sb, "<b>Cuotas (categoría %s, $ %s por mes)</b>\n\n", esc(c.Categoria), ars(c.CuotaActual))
	} else {
		sb.WriteString("<b>Cuotas</b>\n\n")
	}
	for i, q := range c.Items {
		if i == 6 {
			fmt.Fprintf(&sb, "… y %d más en la app\n", len(c.Items)-i)
			break
		}
		mark := "·"
		switch q.Estado {
		case "pagada":
			mark = "✓"
		case "vencida":
			mark = "✗"
		}
		fmt.Fprintf(&sb, "%s %s: %s\n", mark, monthLabel(q.Period, false), cuotaEstado(q))
	}
	if c.Vencidas > 0 {
		fmt.Fprintf(&sb, "\nVencidas sin marcar: %d ($ %s).", c.Vencidas, ars(c.Adeudado))
	}
	sb.WriteString("\n\n<i>ARCA no informa los pagos por web service: la app sólo sabe lo que marcás como pagado. Usá /pagada cuando pagues.</i>")
	return sb.String(), nil
}

// cmdPagada asks to confirm marking a cuota as paid: the given period
// (AAAA-MM), or one of the unpaid ones with a button each.
func (b *Bot) cmdPagada(ctx context.Context, args []string) (string, *keyboard, error) {
	c, err := b.svc.Cuotas(ctx)
	if err != nil {
		return "", nil, err
	}
	var unpaid []app.Cuota
	for _, q := range c.Items {
		if len(args) > 0 && q.Period != args[0] {
			continue
		}
		if q.Estado == "pagada" {
			return fmt.Sprintf("La cuota de %s ya figura como pagada el %s.", monthLabel(q.Period, false), dmy(q.Pago.PaidAt)), nil, nil
		}
		unpaid = append(unpaid, q)
	}
	switch {
	case len(unpaid) == 0 && len(args) > 0:
		return "No encuentro la cuota " + esc(args[0]) + ". Usá el formato AAAA-MM, por ejemplo /pagada " + b.cfg.now().Format("2006-01") + ".", nil, nil
	case len(unpaid) == 0:
		return "No hay cuotas pendientes. 🎉", nil, nil
	}
	const note = "\n\n<i>Sólo queda registrado en la app: no paga nada en ARCA.</i>"
	cancel := button{Text: "Cancelar", CallbackData: "cancelar"}
	if len(unpaid) == 1 {
		q := unpaid[0]
		text := fmt.Sprintf("¿Marco como pagada la cuota de <b>%s</b> ($ %s), con fecha de hoy?", monthLabel(q.Period, false), ars(q.Monto)) + note
		return text, &keyboard{InlineKeyboard: [][]button{{{Text: "Sí, marcar como pagada", CallbackData: "pagada:" + q.Period}, cancel}}}, nil
	}
	kb := &keyboard{}
	for i, q := range unpaid {
		if i == 6 {
			break
		}
		kb.InlineKeyboard = append(kb.InlineKeyboard, []button{{Text: monthLabel(q.Period, false) + ": " + cuotaEstado(q), CallbackData: "pagada:" + q.Period}})
	}
	kb.InlineKeyboard = append(kb.InlineKeyboard, []button{cancel})
	return "¿Qué cuota pagaste? La marco como pagada con fecha de hoy." + note, kb, nil
}

// callback handles an inline button. It returns the new text of the message
// and a short notification.
func (b *Bot) callback(ctx context.Context, data string) (string, string) {
	period, ok := strings.CutPrefix(data, "pagada:")
	if !ok {
		return "Cancelado.", ""
	}
	c, err := b.svc.Cuotas(ctx)
	if err != nil {
		return "No pude marcar la cuota: " + esc(err.Error()), "Error"
	}
	for _, q := range c.Items {
		if q.Period != period {
			continue
		}
		if q.Estado == "pagada" {
			return fmt.Sprintf("La cuota de %s ya estaba marcada como pagada.", monthLabel(period, false)), ""
		}
		p := store.CuotaPayment{Period: period, PaidAt: b.cfg.now().Format("2006-01-02"), Amount: q.Monto, Note: "marcada desde Telegram"}
		if err := b.svc.Store.SavePayment(ctx, p); err != nil {
			return "No pude marcar la cuota: " + esc(err.Error()), "Error"
		}
		return fmt.Sprintf("✓ Cuota de %s marcada como pagada ($ %s).", monthLabel(period, false), ars(q.Monto)), "Listo"
	}
	return "Esa cuota ya no está en la lista.", ""
}

func (b *Bot) cmdBuzon(ctx context.Context) (string, error) {
	msgs, err := b.svc.Store.ListMessages(ctx, 1)
	if err != nil {
		return "", err
	}
	last, _ := b.svc.Store.GetValue(ctx, "last_mailbox_sync")
	if len(msgs) == 0 {
		return fmt.Sprintf("No tenés comunicaciones sin leer.\n\n<i>Buzón revisado: %s</i>", ago(last)), nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%d sin leer</b>\n\n", len(msgs))
	writeMessages(&sb, msgs)
	fmt.Fprintf(&sb, "\n<i>Abrilas desde la app o desde ARCA (abrirlas las marca como leídas). Buzón revisado: %s</i>", ago(last))
	return sb.String(), nil
}

func (b *Bot) cmdSincronizar(ctx context.Context) (string, error) {
	imported, mail, err := b.sync(ctx)
	if err == errSyncRunning {
		return "Ya hay una sincronización en curso, probá en un rato.", nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Comprobantes nuevos: %d\nComunicaciones revisadas: %d\n", imported, mail)
	if err != nil {
		fmt.Fprintf(&sb, "\n⚠️ Hubo errores: %s", esc(err.Error()))
	}
	return sb.String(), nil
}

// recatText describes what the next recategorization would give.
func recatText(cs app.CategoryStatus) string {
	switch {
	case cs.Excluido:
		return "lo facturado supera la categoría más alta: consultá con tu contador"
	case cs.Sugerida == "":
		return ""
	case cs.Sugerida == cs.Letra:
		return fmt.Sprintf("seguís en la categoría <b>%s</b>", esc(cs.Letra))
	case cs.Letra == "":
		return fmt.Sprintf("te corresponde la categoría <b>%s</b>", esc(cs.Sugerida))
	}
	return fmt.Sprintf("te corresponde la categoría <b>%s</b> (hoy estás en la %s)", esc(cs.Sugerida), esc(cs.Letra))
}
