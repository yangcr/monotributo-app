package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/store"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"), arca.EnvMock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hash, _ := bcrypt.GenerateFromPassword([]byte("correcta-de-prueba"), bcrypt.MinCost)
	log := slog.New(slog.DiscardHandler)
	return Handler(Options{Service: app.New(arca.NewMockClient(20111111112), st, 20111111112, log), Log: log, PasswordHash: hash})
}

func login(h http.Handler, ip, password string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"`+password+`"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("CF-Connecting-IP", ip)
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLoginThrottling(t *testing.T) {
	if testing.Short() {
		t.Skip("lento: cada intento fallido espera 500 ms")
	}
	h := testHandler(t)
	// Per IP: the 6th attempt is refused even with the right password.
	for i := 0; i < failPerIP; i++ {
		if w := login(h, "198.51.100.1", "mal"); w.Code != http.StatusUnauthorized {
			t.Fatalf("intento %d: %d", i, w.Code)
		}
	}
	if w := login(h, "198.51.100.1", "correcta-de-prueba"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("por IP: esperaba 429, %d", w.Code)
	}
	// Another IP still works, and the session cookie is Secure behind HTTPS.
	w := login(h, "198.51.100.2", "correcta-de-prueba")
	if w.Code != http.StatusOK {
		t.Fatalf("otra IP: %d", w.Code)
	}
	if c := w.Result().Cookies(); len(c) != 1 || !c[0].Secure || !c[0].HttpOnly {
		t.Fatalf("cookie: %+v", c)
	}
}

func call(t *testing.T, h http.Handler, method, path, body string) map[string]any {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	out["_status"] = float64(w.Code)
	return out
}

func TestCalculatorRows(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"), arca.EnvMock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.DiscardHandler)
	h := Handler(Options{Service: app.New(arca.NewMockClient(20111111112), st, 20111111112, log), Log: log}) // no password

	got := call(t, h, "GET", "/api/calculator", "")
	if rows := got["rows"].([]any); len(rows) != len(defaultCalcRows) {
		t.Fatalf("rubros por defecto: %v", rows)
	}
	call(t, h, "PATCH", "/api/calculator", `{"values":{"vivienda":1000,"comida":500}}`)

	// Rename/keep "comida", drop "vivienda": its remembered amount goes away.
	put := call(t, h, "PUT", "/api/calculator/rows", `{"rows":[{"id":"comida","label":"Comida","persist":true},{"id":"m","label":"Mono","kind":"monotributo"}]}`)
	if put["_status"].(float64) != 200 {
		t.Fatalf("PUT: %v", put)
	}
	got = call(t, h, "GET", "/api/calculator", "")
	vals := got["values"].(map[string]any)
	if _, ok := vals["vivienda"]; ok || vals["comida"].(float64) != 500 {
		t.Fatalf("valores: %v", vals)
	}
	if rows := got["rows"].([]any); len(rows) != 2 || rows[1].(map[string]any)["persist"] != true {
		t.Fatalf("rubros: %v", rows)
	}

	for _, bad := range []string{
		`{"rows":[{"id":"a","label":""}]}`,
		`{"rows":[{"id":"a","label":"x"},{"id":"a","label":"y"}]}`,
		`{"rows":[{"id":"A B","label":"x"}]}`,
		`{"rows":[{"id":"a","label":"x","kind":"monotributo"},{"id":"b","label":"y","kind":"monotributo"}]}`,
	} {
		if r := call(t, h, "PUT", "/api/calculator/rows", bad); r["_status"].(float64) != 400 {
			t.Errorf("%s: esperaba 400, %v", bad, r["_status"])
		}
	}
}
