package telegram

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/store"
)

const (
	testToken = "123456:SECRETO-de-prueba"
	testChat  = int64(42)
	testCUIT  = int64(20111111112)
)

// newTestBot returns a bot over the mock ARCA client with its history
// imported, two unread Buzón messages and cuotas tracked since 3 months ago.
func newTestBot(t *testing.T, apiURL string, now time.Time) (*Bot, *app.Service) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"), arca.EnvMock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.DiscardHandler)
	svc := app.New(arca.NewMockClient(testCUIT), st, testCUIT, log)
	ctx := context.Background()
	set, _ := st.GetSettings(ctx)
	set.PtoVtaC, set.PtoVtaE = arca.MockPtoVtaC, arca.MockPtoVtaE
	set.CuotaDesde = time.Now().In(arca.ArgentinaTZ).AddDate(0, -3, 0).Format("2006-01")
	if err := st.SaveSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SyncInvoices(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SyncMailbox(ctx); err != nil {
		t.Fatal(err)
	}
	if apiURL == "" {
		apiURL = "http://127.0.0.1:1"
	}
	b, err := New(Config{Token: testToken, ChatIDs: []int64{testChat}, APIURL: apiURL, now: func() time.Time { return now }}, svc, log)
	if err != nil {
		t.Fatal(err)
	}
	return b, svc
}

func TestCommands(t *testing.T) {
	b, _ := newTestBot(t, "", time.Now())
	ctx := context.Background()
	for cmd, want := range map[string]string{
		"/estado":           "Facturado en 12 meses",
		"/estado@mi_bot":    "Próxima recategorización",
		"/facturas 3":       "Últimos 3 comprobantes",
		"/meses":            "Total",
		"/cuotas":           "Cuotas",
		"/buzon":            "2 sin leer",
		"/ayuda":            "/sincronizar",
		"/sincronizar":      "Comprobantes nuevos: 0",
		"/borrar_todo":      "No conozco ese comando",
		"hola":              "Probá /ayuda",
		"/pagada 1999-01":   "No encuentro la cuota",
		"/facturas -5 algo": "Últimos 10 comprobantes",
	} {
		r := b.command(ctx, cmd)
		if !strings.Contains(r.text, want) {
			t.Errorf("%s: esperaba %q en:\n%s", cmd, want, r.text)
		}
		if strings.HasPrefix(cmd, "/") && !strings.HasPrefix(r.text, "<i>[simulación]</i>") {
			t.Errorf("%s: falta la marca de entorno", cmd)
		}
	}
}

func TestPagada(t *testing.T) {
	b, svc := newTestBot(t, "", time.Now().In(arca.ArgentinaTZ))
	ctx := context.Background()
	r := b.command(ctx, "/pagada")
	if r.kb == nil {
		t.Fatalf("esperaba botones de confirmación: %s", r.text)
	}
	data := r.kb.InlineKeyboard[0][0].CallbackData
	period, ok := strings.CutPrefix(data, "pagada:")
	if !ok {
		t.Fatalf("callback inesperado %q", data)
	}
	// Cancel changes nothing.
	if text, _ := b.callback(ctx, "cancelar"); text != "Cancelado." {
		t.Fatalf("cancelar: %s", text)
	}
	if pays, _ := svc.Store.ListPayments(ctx); len(pays) != 0 {
		t.Fatalf("cancelar registró un pago: %v", pays)
	}
	if text, _ := b.callback(ctx, data); !strings.Contains(text, "marcada como pagada") {
		t.Fatalf("confirmar: %s", text)
	}
	pays, _ := svc.Store.ListPayments(ctx)
	if p, ok := pays[period]; !ok || p.Amount <= 0 {
		t.Fatalf("no se guardó el pago de %s: %v", period, pays)
	}
	if text, _ := b.callback(ctx, data); !strings.Contains(text, "ya estaba") {
		t.Fatalf("segunda vez: %s", text)
	}
}

func TestAlertsAreSentOnce(t *testing.T) {
	now := time.Now().In(arca.ArgentinaTZ)
	b, svc := newTestBot(t, "", now)
	ctx := context.Background()
	b.cfg.CertExpiry = func() time.Time { return now.Add(5 * 24 * time.Hour) }

	first := strings.Join(b.alerts(ctx, now), "\n---\n")
	for _, want := range []string{"2 comunicaciones nuevas", "certificado de ARCA vence", "no está marcada como pagada"} {
		if !strings.Contains(first, want) {
			t.Errorf("esperaba %q en:\n%s", want, first)
		}
	}
	if again := b.alerts(ctx, now); len(again) != 0 {
		t.Fatalf("los avisos se repiten: %v", again)
	}

	// A lower category puts billing over its ceiling: one alert, then quiet.
	set, _ := svc.Store.GetSettings(ctx)
	set.CategoriaManual = "A"
	_ = svc.Store.SaveSettings(ctx, set)
	if got := strings.Join(b.alerts(ctx, now), "\n"); !strings.Contains(got, "tope") {
		t.Fatalf("esperaba aviso de tope: %s", got)
	}
	if again := b.alerts(ctx, now); len(again) != 0 {
		t.Fatalf("el aviso de tope se repite: %v", again)
	}

	// Sync errors: told once, and told again when it recovers.
	_ = svc.Store.SetValue(ctx, keySyncErr, "WSAA: cms.cert.untrusted")
	if got := strings.Join(b.alerts(ctx, now), "\n"); !strings.Contains(got, "cms.cert.untrusted") {
		t.Fatalf("esperaba aviso de error: %s", got)
	}
	if again := b.alerts(ctx, now); len(again) != 0 {
		t.Fatalf("el error se repite: %v", again)
	}
	_ = svc.Store.SetValue(ctx, keySyncErr, "")
	if got := strings.Join(b.alerts(ctx, now), "\n"); !strings.Contains(got, "volvió a funcionar") {
		t.Fatalf("esperaba aviso de recuperación: %s", got)
	}
}

func TestRecategorizacionAlert(t *testing.T) {
	now := time.Date(2027, time.January, 25, 10, 0, 0, 0, arca.ArgentinaTZ)
	b, _ := newTestBot(t, "", now)
	ctx := context.Background()
	if got := strings.Join(b.alerts(ctx, now), "\n"); !strings.Contains(got, "01/02 empieza la recategorización") {
		t.Fatalf("esperaba recordatorio de recategorización: %s", got)
	}
	if got := strings.Join(b.alerts(ctx, now), "\n"); strings.Contains(got, "recategorización semestral") {
		t.Fatal("el recordatorio se repite")
	}
}

func TestAutoSync(t *testing.T) {
	now := time.Now().In(arca.ArgentinaTZ)
	b, svc := newTestBot(t, "", now)
	b.cfg.SyncEvery = 6 * time.Hour
	ctx := context.Background()
	if !b.syncDue(ctx, now) {
		t.Fatal("la primera sincronización debería tocar ya")
	}
	b.autoSync(ctx, now)
	if v, _ := svc.Store.GetValue(ctx, keySyncErr); v != "" {
		t.Fatalf("error inesperado: %s", v)
	}
	if b.syncDue(ctx, now.Add(time.Hour)) || !b.syncDue(ctx, now.Add(6*time.Hour)) {
		t.Fatal("intervalo de sincronización incorrecto")
	}
}

// fakeTelegram serves getUpdates once with the given updates and records
// sendMessage calls.
type fakeTelegram struct {
	mu      sync.Mutex
	updates []update
	sent    []map[string]any
	gotSend chan struct{}
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method, ok := strings.CutPrefix(r.URL.Path, "/bot"+testToken+"/")
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	var result any = true
	switch method {
	case "getMe":
		result = user{ID: 1, Username: "prueba_bot"}
	case "getUpdates":
		f.mu.Lock()
		ups := f.updates
		f.updates = nil
		f.mu.Unlock()
		if len(ups) == 0 {
			select {
			case <-r.Context().Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
		result = ups
	case "sendMessage":
		f.mu.Lock()
		f.sent = append(f.sent, body)
		f.mu.Unlock()
		f.gotSend <- struct{}{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func TestPollOnlyAnswersAllowedChats(t *testing.T) {
	f := &fakeTelegram{gotSend: make(chan struct{}, 10), updates: []update{
		{UpdateID: 1, Message: &message{MessageID: 1, Chat: chat{ID: 99}, From: &user{ID: 99, Username: "extraño"}, Text: "/estado"}},
		{UpdateID: 2, Message: &message{MessageID: 2, Chat: chat{ID: testChat}, From: &user{ID: testChat}, Text: "/ayuda"}},
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	b, _ := newTestBot(t, srv.URL, time.Now())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.poll(ctx); close(done) }()
	select {
	case <-f.gotSend:
	case <-time.After(5 * time.Second):
		t.Fatal("el bot no respondió")
	}
	time.Sleep(300 * time.Millisecond) // a reply to chat 99 would arrive by now
	cancel()
	<-done

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 1 {
		t.Fatalf("esperaba 1 respuesta, hubo %d: %v", len(f.sent), f.sent)
	}
	if id := f.sent[0]["chat_id"].(float64); int64(id) != testChat {
		t.Fatalf("respondió al chat %v", id)
	}
}

func TestTransportErrorsHideToken(t *testing.T) {
	c := newClient("http://127.0.0.1:1", testToken)
	_, err := c.getMe(context.Background())
	if err == nil {
		t.Fatal("esperaba error de conexión")
	}
	if strings.Contains(err.Error(), "SECRETO") {
		t.Fatalf("el error expone el token: %v", err)
	}
}

func TestUnauthorizedToken(t *testing.T) {
	srv := httptest.NewServer(&fakeTelegram{})
	defer srv.Close()
	_, err := newClient(srv.URL, "otro:token").getMe(context.Background())
	if !unauthorized(err) {
		t.Fatalf("esperaba 401: %v", err)
	}
}

func TestFormat(t *testing.T) {
	for got, want := range map[string]string{
		ars(1234567.5):              "1.234.568",
		ars(-950):                   "-950",
		money(1999.999, "DOL"):      "US$ 2.000,00",
		money(-12.5, "060"):         "€ -12,50",
		money(100, "PES"):           "$ 100",
		pct(99.84):                  "99,8%",
		monthLabel("2026-12", true): "dic 2026",
		dmy("2026-11-20"):           "20/11/2026",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestParseChatIDs(t *testing.T) {
	ids, err := ParseChatIDs(" 42, -1001234 ,")
	if err != nil || len(ids) != 2 || ids[1] != -1001234 {
		t.Fatalf("%v %v", ids, err)
	}
	if _, err := ParseChatIDs("@usuario"); err == nil {
		t.Fatal("esperaba error")
	}
}
