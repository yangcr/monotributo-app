// Command server runs the monotributo app backend.
//
// Usage:
//
//	server                         run the HTTP server (configured by env vars
//	                               and, if present, an env file: see loadEnvFile)
//	server gen-csr -cuit N [-o dir] generate an RSA key + CSR for ARCA's WSASS
//	server hash-password            read a password from stdin, print its bcrypt hash
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // America/Argentina/Buenos_Aires inside minimal containers

	"golang.org/x/crypto/bcrypt"

	"monotributo/internal/api"
	"monotributo/internal/app"
	"monotributo/internal/arca"
	"monotributo/internal/envfile"
	"monotributo/internal/store"
	"monotributo/internal/telegram"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "gen-csr":
			if err := genCSR(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "error:", err)
				os.Exit(1)
			}
			return
		case "hash-password":
			if err := hashPassword(); err != nil {
				fmt.Fprintln(os.Stderr, "error:", err)
				os.Exit(1)
			}
			return
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// pathVars hold file system paths: when they come from an env file and are
// relative, they are resolved against the file's directory.
var pathVars = map[string]bool{"DATA_DIR": true, "STATIC_DIR": true, "ARCA_CERT_PATH": true, "ARCA_KEY_PATH": true}

// loadEnvFile loads ENV_FILE if set (it must exist), otherwise the first of
// .env and ../.env that exists, so `go run` from backend/ picks up the
// repository's .env. Variables already in the environment are kept. It
// returns the file used, or "" if none.
func loadEnvFile() (string, error) {
	candidates := []string{".env", filepath.Join("..", ".env")}
	explicit := os.Getenv("ENV_FILE")
	if explicit != "" {
		candidates = []string{explicit}
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err != nil {
			if explicit != "" {
				return "", fmt.Errorf("ENV_FILE: %w", err)
			}
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		set, err := envfile.Load(abs)
		if err != nil {
			return "", err
		}
		for _, k := range set {
			if v := os.Getenv(k); pathVars[k] && v != "" && !filepath.IsAbs(v) {
				_ = os.Setenv(k, filepath.Join(filepath.Dir(abs), v))
			}
		}
		return abs, nil
	}
	return "", nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func run() error {
	envFile, err := loadEnvFile()
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if env("LOG_LEVEL", "info") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	if envFile != "" {
		log.Info("configuración cargada", "env_file", envFile)
	}

	arcaEnv, err := arca.ParseEnv(env("ARCA_ENV", "mock"), env("ARCA_ALLOW_PRODUCTION", "false") == "true")
	if err != nil {
		return err
	}
	cuit, _ := strconv.ParseInt(strings.ReplaceAll(env("ARCA_CUIT", "20111111112"), "-", ""), 10, 64)
	if !app.ValidCUIT(cuit) {
		return fmt.Errorf("ARCA_CUIT inválido: %d", cuit)
	}

	// Without DATA_DIR, data/ lives next to the env file (the repository root
	// in development), or in the working directory if there is none.
	defData := "./data"
	if envFile != "" {
		defData = filepath.Join(filepath.Dir(envFile), "data")
	}
	dataDir := env("DATA_DIR", defData)

	// Likewise, in development serve the built frontend next to the env file
	// (frontend/dist) when STATIC_DIR is not set. The Docker image sets it.
	staticDir := env("STATIC_DIR", "")
	if staticDir == "" && envFile != "" {
		if d := filepath.Join(filepath.Dir(envFile), "frontend", "dist"); fileExists(filepath.Join(d, "index.html")) {
			staticDir = d
		}
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	// One database per environment: mock/homo/prod data never mix.
	st, err := store.Open(filepath.Join(dataDir, "monotributo-"+string(arcaEnv)+".db"), arcaEnv)
	if err != nil {
		return err
	}
	defer st.Close()

	var client arca.Client
	certInfo := func() *api.CertInfo { return &api.CertInfo{} }
	if arcaEnv == arca.EnvMock {
		client = arca.NewMockClient(cuit)
		certInfo = func() *api.CertInfo {
			return &api.CertInfo{Configured: false, Error: "modo mock: no se usa certificado"}
		}
	} else {
		var creds *arca.Credentials
		// Homologación y producción usan certificados distintos (WSASS vs.
		// "Administración de Certificados Digitales"): prod va en certs/prod.
		certDir := filepath.Join(dataDir, "certs")
		if arcaEnv == arca.EnvProd {
			certDir = filepath.Join(certDir, "prod")
		}
		certPath, keyPath := env("ARCA_CERT_PATH", filepath.Join(certDir, "arca.crt")), env("ARCA_KEY_PATH", filepath.Join(certDir, "arca.key"))
		creds, cerr := arca.LoadCredentials(certPath, keyPath)
		if cerr != nil {
			log.Warn("certificado ARCA no disponible: las llamadas autenticadas van a fallar", "err", cerr)
		}
		certInfo = func() *api.CertInfo {
			if creds == nil {
				return &api.CertInfo{Error: cerr.Error()}
			}
			sub := creds.Cert.Subject
			return &api.CertInfo{
				Configured: true, Subject: sub.String(), Alias: sub.CommonName, NotAfter: creds.Cert.NotAfter,
				CUIT: strings.TrimSpace(strings.TrimPrefix(sub.SerialNumber, "CUIT")),
			}
		}
		client, err = arca.NewSOAPClient(arca.Config{Env: arcaEnv, CUIT: cuit, Credentials: creds, Tickets: st, Debug: level == slog.LevelDebug})
		if err != nil {
			return err
		}
	}
	readOnly := env("ARCA_READ_ONLY", "false") == "true"
	if readOnly {
		client = arca.ReadOnly(client)
		log.Warn("ARCA_READ_ONLY=true: sólo consultas, no se emiten comprobantes ni se leen comunicaciones del Buzón")
	}
	svc := app.New(client, st, cuit, log)

	if arcaEnv == arca.EnvMock {
		seedMock(svc, log)
	} else {
		// Category table: the last one read from ARCA, kept up to date daily
		// unless MONOTRIBUTO_TABLA_AUTO=false. The mock never goes online.
		svc.LoadCategoryTable(context.Background())
		svc.TableAutoUpdate = env("MONOTRIBUTO_TABLA_AUTO", "true") != "false"
	}

	var hash []byte
	switch {
	case env("APP_PASSWORD_HASH", "") != "":
		hash = []byte(env("APP_PASSWORD_HASH", ""))
	case env("APP_PASSWORD", "") != "":
		hash, err = bcrypt.GenerateFromPassword([]byte(env("APP_PASSWORD", "")), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
	default:
		log.Warn("APP_PASSWORD no definido: la app no pide login. Protegela con Cloudflare Access antes de exponerla.")
	}

	h := api.Handler(api.Options{Service: svc, Log: log, PasswordHash: hash, StaticDir: staticDir, CertInfo: certInfo, ReadOnly: readOnly})
	addr := env("LISTEN_ADDR", ":"+env("PORT", "8080"))
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if svc.TableAutoUpdate {
		go svc.KeepCategoryTableUpdated(ctx)
	}
	if err := startTelegram(ctx, svc, log, certInfo); err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()

	log.Info("servidor iniciado", "addr", addr, "arca_env", arcaEnv, "cuit", cuit)
	if arcaEnv == arca.EnvProd {
		log.Warn("ATENCIÓN: entorno de PRODUCCIÓN, los comprobantes emitidos son reales")
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// startTelegram starts the Telegram bot when TELEGRAM_BOT_TOKEN is set.
func startTelegram(ctx context.Context, svc *app.Service, log *slog.Logger, certInfo func() *api.CertInfo) error {
	token := env("TELEGRAM_BOT_TOKEN", "")
	if token == "" {
		return nil
	}
	ids, err := telegram.ParseChatIDs(env("TELEGRAM_CHAT_ID", ""))
	if err != nil {
		return err
	}
	hours, err := strconv.ParseFloat(env("TELEGRAM_SYNC_HOURS", "6"), 64)
	if err != nil || hours < 0 {
		return errors.New("TELEGRAM_SYNC_HOURS: indicá un número de horas (0 desactiva la sincronización automática)")
	}
	if hours > 0 && hours < 1 {
		hours = 1 // do not hammer ARCA
	}
	bot, err := telegram.New(telegram.Config{
		Token:     token,
		ChatIDs:   ids,
		APIURL:    env("TELEGRAM_API_URL", telegram.DefaultAPIURL),
		SyncEvery: time.Duration(hours * float64(time.Hour)),
		CertExpiry: func() time.Time {
			if ci := certInfo(); ci.Configured {
				return ci.NotAfter
			}
			return time.Time{}
		},
	}, svc, log)
	if err != nil {
		return err
	}
	go bot.Run(ctx)
	return nil
}

// seedMock configures points of sale and imports the fake history.
func seedMock(svc *app.Service, log *slog.Logger) {
	ctx := context.Background()
	st, _ := svc.Store.GetSettings(ctx)
	if st.PtoVtaC == 0 && st.PtoVtaE == 0 {
		st.PtoVtaC, st.PtoVtaE = arca.MockPtoVtaC, arca.MockPtoVtaE
		st.DomicilioCom = "Av. Corrientes 1234, piso 5, CABA"
		st.IngresosBrutos = "Exento"
		st.InicioActividad = "2022-03-01"
		cur := time.Now().In(arca.ArgentinaTZ)
		st.CuotaDesde = cur.AddDate(0, -5, 0).Format("2006-01")
		_ = svc.Store.SaveSettings(ctx, st)
		// Paid cuotas except last month, to show an overdue one.
		for m := 2; m <= 5; m++ {
			d := cur.AddDate(0, -m, 0)
			_ = svc.Store.SavePayment(ctx, store.CuotaPayment{Period: d.Format("2006-01"), PaidAt: d.Format("2006-01") + "-18", Amount: 84612.93})
		}
	}
	if _, err := svc.SyncInvoices(ctx); err != nil {
		log.Warn("mock: sync facturas", "err", err)
	}
	if _, err := svc.SyncMailbox(ctx); err != nil {
		log.Warn("mock: sync buzón", "err", err)
	}
}

// oidSerialNumber is the X.520 serialNumber attribute ("CUIT nnnnnnnnnnn").
var oidSerialNumber = asn1.ObjectIdentifier{2, 5, 4, 5}

func genCSR(args []string) error {
	fs := flag.NewFlagSet("gen-csr", flag.ExitOnError)
	cuitStr := fs.String("cuit", "", "CUIT (11 dígitos)")
	org := fs.String("org", "Monotributo App", "organización (O)")
	cn := fs.String("cn", "monotributo-app", "nombre del sistema (CN); usalo como alias en WSASS")
	out := fs.String("o", "./data/certs", "directorio de salida")
	_ = fs.Parse(args)

	cuit := strings.ReplaceAll(*cuitStr, "-", "")
	n, err := strconv.ParseInt(cuit, 10, 64)
	if err != nil || !app.ValidCUIT(n) {
		return errors.New("indicá un CUIT válido con -cuit")
	}
	if err := os.MkdirAll(*out, 0o700); err != nil {
		return err
	}
	keyPath := filepath.Join(*out, "arca.key")
	if _, err := os.Stat(keyPath); err == nil {
		return fmt.Errorf("%s ya existe: no lo sobrescribo", keyPath)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	tpl := &x509.CertificateRequest{
		Subject: pkix.Name{
			Country:      []string{"AR"},
			Organization: []string{*org},
			CommonName:   *cn,
			ExtraNames:   []pkix.AttributeTypeAndValue{{Type: oidSerialNumber, Value: "CUIT " + cuit}},
		},
		SignatureAlgorithm: x509.SHA256WithRSA,
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tpl, key)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	csrPath := filepath.Join(*out, "arca.csr")
	if err := os.WriteFile(csrPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}), 0o644); err != nil {
		return err
	}
	fmt.Printf(`Listo:
  clave privada: %s  (no la compartas)
  pedido (CSR):  %s

Siguientes pasos (homologación):
  1. Entrá a ARCA con tu clave fiscal y adherí el servicio "WSASS - Autogestión Certificados Homologación".
  2. En WSASS > "Nuevo Certificado": alias %q, pegá el contenido de %s.
  3. Guardá el certificado que te devuelve como %s
  4. En WSASS > "Crear autorización a servicio", autorizá ese alias para:
       wsfe, wsfex, ws_sr_constancia_inscripcion, veconsumerws
  5. Iniciá la app con ARCA_ENV=homo.
`, keyPath, csrPath, *cn, csrPath, filepath.Join(*out, "arca.crt"))
	return nil
}

func hashPassword() error {
	fmt.Fprint(os.Stderr, "contraseña: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return err
	}
	pw := strings.TrimRight(line, "\r\n")
	if len(pw) < 8 {
		return errors.New("usá al menos 8 caracteres")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	fmt.Println(string(h))
	return nil
}
