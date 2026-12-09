package app

import (
	"context"
	"fmt"
	"time"

	"monotributo/internal/arca"
	"monotributo/internal/monotributo"
	"monotributo/internal/store"
)

// MonthStat is the billing of one month, split by origin.
type MonthStat struct {
	Month    string  `json:"month"` // YYYY-MM
	App      float64 `json:"app"`
	External float64 `json:"external"`
	Total    float64 `json:"total"`
}

// CategoryStatus compares billing with the category ceiling.
type CategoryStatus struct {
	Letra           string                `json:"letra"`
	Fuente          string                `json:"fuente"` // padron | manual | ninguna
	Categoria       *monotributo.Category `json:"categoria,omitempty"`
	Facturado12m    float64               `json:"facturado12m"`
	Desde           string                `json:"desde"`
	Hasta           string                `json:"hasta"`
	Porcentaje      float64               `json:"porcentaje"`
	Disponible      float64               `json:"disponible"`
	Sugerida        string                `json:"sugerida"`
	Excluido        bool                  `json:"excluido"`
	Cuota           float64               `json:"cuota"`
	TablaVigencia   string                `json:"tablaVigencia"`
	TablaFuente     string                `json:"tablaFuente"`
	Recategorizar   string                `json:"recategorizacion"`
	PromedioMensual float64               `json:"promedioMensual"`
}

// Action is something the user should look at.
type Action struct {
	Level string `json:"level"` // info | warn | danger
	Title string `json:"title"`
	Body  string `json:"body"`
	Link  string `json:"link,omitempty"`
}

// Dashboard is the payload of GET /api/dashboard.
type Dashboard struct {
	Env        arca.Env         `json:"env"`
	Profile    *arca.Persona    `json:"profile"`
	ProfileErr string           `json:"profileError,omitempty"`
	Category   CategoryStatus   `json:"category"`
	Months     []MonthStat      `json:"months"`
	Latest     []*store.Invoice `json:"latest"`
	Cuotas     *CuotasSummary   `json:"cuotas"`
	Actions    []Action         `json:"actions"`
	UnreadMail int              `json:"unreadMail"`
	LastSync   string           `json:"lastInvoiceSync"`
	Settings   store.Settings   `json:"settings"`
}

// signedARS returns the ARS amount of a voucher (negative for credit notes).
func signedARS(i *store.Invoice) float64 {
	if i.IsCredit() {
		return -i.TotalARS
	}
	return i.TotalARS
}

// Billing returns monthly stats for the last 12 months (including the current one).
func (s *Service) Billing(ctx context.Context) ([]MonthStat, float64, string, string, error) {
	t := now()
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, arca.ArgentinaTZ).AddDate(0, -11, 0)
	desde, hasta := dateStr(first), dateStr(t)
	invs, err := s.Store.ListInvoices(ctx, store.InvoiceFilter{Desde: desde, Hasta: hasta})
	if err != nil {
		return nil, 0, "", "", err
	}
	months := make([]MonthStat, 12)
	idx := map[string]int{}
	for i := range months {
		m := first.AddDate(0, i, 0).Format("2006-01")
		months[i].Month = m
		idx[m] = i
	}
	total := 0.0
	for _, inv := range invs {
		if len(inv.Fecha) < 7 {
			continue
		}
		i, ok := idx[inv.Fecha[:7]]
		if !ok {
			continue
		}
		v := signedARS(inv)
		if inv.Source == "app" {
			months[i].App += v
		} else {
			months[i].External += v
		}
		months[i].Total += v
		total += v
	}
	for i := range months {
		months[i].App, months[i].External, months[i].Total = round2(months[i].App), round2(months[i].External), round2(months[i].Total)
	}
	return months, round2(total), desde, hasta, nil
}

func (s *Service) categoryStatus(profile *arca.Persona, st store.Settings, facturado float64, months []MonthStat) CategoryStatus {
	cs := CategoryStatus{
		Facturado12m:  facturado,
		TablaVigencia: monotributo.Current().ValidFrom,
		TablaFuente:   monotributo.Current().Source,
		Recategorizar: dateStr(monotributo.Recategorizacion(now())),
		Fuente:        "ninguna",
	}
	active := 0
	for _, m := range months {
		if m.Total != 0 {
			active++
		}
	}
	if active > 0 {
		cs.PromedioMensual = round2(facturado / float64(active))
	}
	switch {
	case st.CategoriaManual != "":
		cs.Letra, cs.Fuente = st.CategoriaManual, "manual"
	case profile != nil && profile.Monotributo != nil && profile.Monotributo.Categoria != "":
		cs.Letra, cs.Fuente = profile.Monotributo.Categoria, "padron"
	}
	if c, ok := monotributo.Lookup(cs.Letra); ok {
		cs.Categoria = &c
		cs.Porcentaje = round2(facturado / c.TopeAnual * 100)
		cs.Disponible = round2(c.TopeAnual - facturado)
		cs.Cuota = c.Cuota(st.Actividad != "bienes")
	}
	if sug, ok := monotributo.ForIncome(facturado); ok {
		cs.Sugerida = sug.Letra
	} else {
		cs.Excluido = true
	}
	return cs
}

// GetDashboard assembles the dashboard.
func (s *Service) GetDashboard(ctx context.Context) (*Dashboard, error) {
	st, err := s.Store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	d := &Dashboard{Env: s.ARCA.Env(), Settings: st, Actions: []Action{}}
	d.Profile, err = s.Profile(ctx, false)
	if err != nil {
		d.ProfileErr = err.Error()
	}
	months, total, desde, hasta, err := s.Billing(ctx)
	if err != nil {
		return nil, err
	}
	d.Months = months
	d.Category = s.categoryStatus(d.Profile, st, total, months)
	d.Category.Desde, d.Category.Hasta = desde, hasta
	if d.Latest, err = s.Store.ListInvoices(ctx, store.InvoiceFilter{Limit: 5}); err != nil {
		return nil, err
	}
	if d.Cuotas, err = s.Cuotas(ctx); err != nil {
		return nil, err
	}
	msgs, err := s.Store.ListMessages(ctx, 1)
	if err != nil {
		return nil, err
	}
	d.UnreadMail = len(msgs)
	d.LastSync, _ = s.Store.GetValue(ctx, "last_invoice_sync")

	// Actions.
	cs := d.Category
	switch {
	case cs.Excluido:
		d.Actions = append(d.Actions, Action{"danger", "Superaste el tope de la categoría K",
			fmt.Sprintf("Facturaste $ %s en los últimos 12 meses. Consultá con tu contador: podrías quedar excluido del Régimen Simplificado.", fmtARS(cs.Facturado12m)), ""})
	case cs.Categoria != nil && cs.Porcentaje >= 100:
		d.Actions = append(d.Actions, Action{"danger", "Superaste el tope de tu categoría",
			fmt.Sprintf("Facturaste $ %s de $ %s (cat. %s). En la próxima recategorización te corresponde la %s.", fmtARS(cs.Facturado12m), fmtARS(cs.Categoria.TopeAnual), cs.Letra, cs.Sugerida), ""})
	case cs.Categoria != nil && cs.Porcentaje >= 80:
		d.Actions = append(d.Actions, Action{"warn", "Te acercás al límite de categoría",
			fmt.Sprintf("Facturaste $ %s de $ %s (%.0f%%). Te quedan $ %s.", fmtARS(cs.Facturado12m), fmtARS(cs.Categoria.TopeAnual), cs.Porcentaje, fmtARS(cs.Disponible)), ""})
	case cs.Categoria == nil:
		d.Actions = append(d.Actions, Action{"info", "No conocemos tu categoría",
			"No pudimos leer tu categoría del padrón. Configurala manualmente para ver el tope y la cuota.", "/configuracion"})
	}
	if d.Cuotas != nil {
		for _, c := range d.Cuotas.Items {
			if c.Estado == "vencida" {
				d.Actions = append(d.Actions, Action{"danger", "Cuota de monotributo vencida",
					fmt.Sprintf("La cuota de %s venció el %s y no la marcaste como pagada.", c.Label, dmy(c.Vencimiento)), "/deudas"})
				break
			}
		}
	}
	if d.UnreadMail > 0 {
		d.Actions = append(d.Actions, Action{"warn", "Tenés comunicaciones sin leer",
			fmt.Sprintf("%d comunicación(es) en tu Domicilio Fiscal Electrónico.", d.UnreadMail), "/buzon"})
	}
	if st.PtoVtaC == 0 && st.PtoVtaE == 0 {
		d.Actions = append(d.Actions, Action{"info", "Configurá tus puntos de venta",
			"Elegí los puntos de venta de web services para emitir y sincronizar facturas.", "/configuracion"})
	}
	return d, nil
}

func fmtARS(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	n := int64(v + 0.5)
	s := fmt.Sprintf("%d", n)
	out := ""
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += "."
		}
		out += string(c)
	}
	if neg {
		return "-" + out
	}
	return out
}

// ---------------------------------------------------------------- cuotas / deudas

// Cuota is the monthly monotributo payment for one period.
type Cuota struct {
	Period      string              `json:"period"`
	Label       string              `json:"label"`
	Vencimiento string              `json:"vencimiento"`
	Monto       float64             `json:"monto"`
	Estado      string              `json:"estado"` // pagada | pendiente | vencida
	DiasRestan  int                 `json:"diasRestan"`
	Pago        *store.CuotaPayment `json:"pago,omitempty"`
}

// CuotasSummary is the debt view. ARCA has no public web service for the
// cuenta corriente, so this tracks payments the user records.
type CuotasSummary struct {
	Categoria   string  `json:"categoria"`
	CuotaActual float64 `json:"cuotaActual"`
	Items       []Cuota `json:"items"`
	Proxima     *Cuota  `json:"proxima,omitempty"`
	Adeudado    float64 `json:"adeudado"`
	Vencidas    int     `json:"vencidas"`
	Fuente      string  `json:"fuente"`
}

var mesesES = []string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// Cuotas lists monthly cuotas from Settings.CuotaDesde (default: the current
// month, so nothing is reported as owed before the user says so) until now.
func (s *Service) Cuotas(ctx context.Context) (*CuotasSummary, error) {
	st, err := s.Store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	pays, err := s.Store.ListPayments(ctx)
	if err != nil {
		return nil, err
	}
	letra := st.CategoriaManual
	if letra == "" {
		if p, err := s.Profile(ctx, false); err == nil && p.Monotributo != nil {
			letra = p.Monotributo.Categoria
		}
	}
	sum := &CuotasSummary{Categoria: letra, Items: []Cuota{}, Fuente: "local"}
	cat, ok := monotributo.Lookup(letra)
	if ok {
		sum.CuotaActual = cat.Cuota(st.Actividad != "bienes")
	}

	t := now()
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, arca.ArgentinaTZ)
	cur := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, arca.ArgentinaTZ)
	start := cur
	if st.CuotaDesde != "" {
		if d, err := time.ParseInLocation("2006-01", st.CuotaDesde, arca.ArgentinaTZ); err == nil && !d.After(cur) {
			start = d
		}
	}
	for m := cur; !m.Before(start); m = m.AddDate(0, -1, 0) {
		period := m.Format("2006-01")
		due := monotributo.DueDate(m.Year(), m.Month(), arca.ArgentinaTZ)
		c := Cuota{
			Period: period, Label: mesesES[m.Month()-1] + " " + fmt.Sprint(m.Year()),
			Vencimiento: dateStr(due), Monto: sum.CuotaActual,
			DiasRestan: int(due.Sub(today).Hours() / 24),
		}
		if p, ok := pays[period]; ok {
			pp := p
			c.Estado, c.Pago = "pagada", &pp
		} else if today.After(due) {
			c.Estado = "vencida"
			sum.Vencidas++
			sum.Adeudado += c.Monto
		} else {
			c.Estado = "pendiente"
		}
		sum.Items = append(sum.Items, c)
	}
	for i := len(sum.Items) - 1; i >= 0; i-- {
		if sum.Items[i].Estado != "pagada" {
			c := sum.Items[i]
			sum.Proxima = &c
			break
		}
	}
	sum.Adeudado = round2(sum.Adeudado)
	return sum, nil
}

// dmy turns "2026-11-20" into "20/11/2026".
func dmy(iso string) string {
	if len(iso) != 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7] + "/" + iso[0:4]
}
