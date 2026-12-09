package arca

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	nsFE     = "http://ar.gov.afip.dif.FEV1/"
	nsFEX    = "http://ar.gov.afip.dif.fexv1/"
	nsPadron = "http://a5.soap.ws.server.puc.sr/"
	nsVETyp  = "http://ve.tecno.afip.gov.ar/domain/service/ws/types"
	nsVECore = "http://core.tecno.afip.gov.ar/model/ws/types"
)

// Config configures the real SOAP client.
type Config struct {
	Env         Env
	CUIT        int64
	Credentials *Credentials
	Tickets     TicketStore
	Debug       bool
}

// SOAPClient talks to ARCA's real web services (homologación or producción).
type SOAPClient struct {
	env  Env
	cuit int64
	ep   Endpoints
	soap *soapClient
	auth *wsaa
}

var _ Client = (*SOAPClient)(nil)

// NewSOAPClient builds a client for a real environment.
func NewSOAPClient(cfg Config) (*SOAPClient, error) {
	ep, err := EndpointsFor(cfg.Env)
	if err != nil {
		return nil, err
	}
	sc := newSOAPClient(cfg.Debug)
	return &SOAPClient{
		env:  cfg.Env,
		cuit: cfg.CUIT,
		ep:   ep,
		soap: sc,
		auth: &wsaa{soap: sc, url: ep.WSAA, env: cfg.Env, creds: cfg.Credentials, store: cfg.Tickets, tickets: map[string]*Ticket{}},
	}, nil
}

// Env returns the environment.
func (c *SOAPClient) Env() Env { return c.env }

// ---------------------------------------------------------------- helpers

func ymd(t time.Time) string { return t.Format("20060102") }

func parseYMD(s string) time.Time {
	s = strings.TrimSpace(s)
	if len(s) >= 8 {
		if t, err := time.ParseInLocation("20060102", s[:8], ArgentinaTZ); err == nil {
			return t
		}
	}
	return time.Time{}
}

func amount(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

func rate(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

// ArgentinaTZ is the timezone used for invoice dates.
var ArgentinaTZ = func() *time.Location {
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		return time.FixedZone("ART", -3*3600)
	}
	return loc
}()

// ARCAError is a business error returned inside a successful SOAP response.
type ARCAError struct {
	Service string
	Code    string
	Msg     string
}

func (e *ARCAError) Error() string { return fmt.Sprintf("%s [%s] %s", e.Service, e.Code, e.Msg) }

// ---------------------------------------------------------------- WSFEv1

type feErr struct {
	Code int    `xml:"Code"`
	Msg  string `xml:"Msg"`
}

type feErrors struct {
	Errors []feErr `xml:"Errors>Err"`
}

func (e feErrors) err() error {
	if len(e.Errors) == 0 {
		return nil
	}
	msgs := make([]string, len(e.Errors))
	for i, x := range e.Errors {
		msgs[i] = fmt.Sprintf("%d: %s", x.Code, x.Msg)
	}
	return &ARCAError{Service: "WSFEv1", Code: strconv.Itoa(e.Errors[0].Code), Msg: strings.Join(msgs, " | ")}
}

func (c *SOAPClient) feAuth(ctx context.Context) (string, error) {
	t, err := c.auth.ticket(ctx, ServiceWSFE)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`<Auth><Token>%s</Token><Sign>%s</Sign><Cuit>%d</Cuit></Auth>`, esc(t.Token), esc(t.Sign), c.cuit), nil
}

func (c *SOAPClient) feCall(ctx context.Context, method, inner string, out any) error {
	body := `<` + method + ` xmlns="` + nsFE + `">` + inner + `</` + method + `>`
	return c.soap.call(ctx, c.ep.WSFE, nsFE+method, soap11, body, out)
}

// FEDummy checks WSFEv1 availability (no auth needed).
func (c *SOAPClient) FEDummy(ctx context.Context) (DummyStatus, error) {
	var r struct {
		R DummyStatus `xml:"FEDummyResult"`
	}
	err := c.feCall(ctx, "FEDummy", "", &r)
	return r.R, err
}

// FELastVoucher returns the last authorized number for ptoVta/cbteTipo.
func (c *SOAPClient) FELastVoucher(ctx context.Context, ptoVta, cbteTipo int) (int64, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return 0, err
	}
	var r struct {
		R struct {
			CbteNro int64 `xml:"CbteNro"`
			feErrors
		} `xml:"FECompUltimoAutorizadoResult"`
	}
	inner := fmt.Sprintf(`%s<PtoVta>%d</PtoVta><CbteTipo>%d</CbteTipo>`, auth, ptoVta, cbteTipo)
	if err := c.feCall(ctx, "FECompUltimoAutorizado", inner, &r); err != nil {
		return 0, err
	}
	return r.R.CbteNro, r.R.err()
}

// FEAuthorize requests a CAE for one voucher (FECAESolicitar).
func (c *SOAPClient) FEAuthorize(ctx context.Context, req FERequest) (*AuthResult, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString(auth)
	fmt.Fprintf(&b, `<FeCAEReq><FeCabReq><CantReg>1</CantReg><PtoVta>%d</PtoVta><CbteTipo>%d</CbteTipo></FeCabReq>`, req.PtoVta, req.CbteTipo)
	b.WriteString(`<FeDetReq><FECAEDetRequest>`)
	fmt.Fprintf(&b, `<Concepto>%d</Concepto><DocTipo>%d</DocTipo><DocNro>%d</DocNro>`, req.Concepto, req.DocTipo, req.DocNro)
	fmt.Fprintf(&b, `<CbteDesde>%d</CbteDesde><CbteHasta>%d</CbteHasta><CbteFch>%s</CbteFch>`, req.Nro, req.Nro, ymd(req.Fecha))
	// Comprobantes C: no IVA discrimination, the whole amount is ImpNeto.
	fmt.Fprintf(&b, `<ImpTotal>%s</ImpTotal><ImpTotConc>0.00</ImpTotConc><ImpNeto>%s</ImpNeto><ImpOpEx>0.00</ImpOpEx><ImpTrib>0.00</ImpTrib><ImpIVA>0.00</ImpIVA>`, amount(req.Total), amount(req.Total))
	if req.Concepto != ConceptoProductos {
		fmt.Fprintf(&b, `<FchServDesde>%s</FchServDesde><FchServHasta>%s</FchServHasta><FchVtoPago>%s</FchVtoPago>`, ymd(req.ServDesde), ymd(req.ServHasta), ymd(req.VtoPago))
	}
	mon := req.MonID
	if mon == "" {
		mon = "PES"
	}
	cot := req.MonCotiz
	if mon == "PES" || cot <= 0 {
		cot = 1
	}
	fmt.Fprintf(&b, `<MonId>%s</MonId><MonCotiz>%s</MonCotiz>`, esc(mon), rate(cot))
	if mon != "PES" {
		b.WriteString(`<CanMisMonExt>N</CanMisMonExt>`)
	}
	fmt.Fprintf(&b, `<CondicionIVAReceptorId>%d</CondicionIVAReceptorId>`, req.CondIVARecept)
	if len(req.Asociados) > 0 {
		b.WriteString(`<CbtesAsoc>`)
		for _, a := range req.Asociados {
			fmt.Fprintf(&b, `<CbteAsoc><Tipo>%d</Tipo><PtoVta>%d</PtoVta><Nro>%d</Nro><Cuit>%d</Cuit><CbteFch>%s</CbteFch></CbteAsoc>`, a.Tipo, a.PtoVta, a.Nro, a.Cuit, ymd(a.Fecha))
		}
		b.WriteString(`</CbtesAsoc>`)
	}
	b.WriteString(`</FECAEDetRequest></FeDetReq></FeCAEReq>`)

	var r struct {
		R struct {
			Cab struct {
				Resultado string `xml:"Resultado"`
			} `xml:"FeCabResp"`
			Det []struct {
				Resultado string  `xml:"Resultado"`
				CAE       string  `xml:"CAE"`
				CAEFchVto string  `xml:"CAEFchVto"`
				CbteDesde int64   `xml:"CbteDesde"`
				CbteFch   string  `xml:"CbteFch"`
				Obs       []feErr `xml:"Observaciones>Obs"`
			} `xml:"FeDetResp>FECAEDetResponse"`
			feErrors
		} `xml:"FECAESolicitarResult"`
	}
	if err := c.feCall(ctx, "FECAESolicitar", b.String(), &r); err != nil {
		return nil, err
	}
	res := &AuthResult{Nro: req.Nro, Fecha: req.Fecha}
	for _, e := range r.R.Errors {
		res.Observations = append(res.Observations, fmt.Sprintf("Error %d: %s", e.Code, e.Msg))
	}
	if len(r.R.Det) > 0 {
		d := r.R.Det[0]
		res.Approved = d.Resultado == "A"
		res.CAE = d.CAE
		res.CAEVto = parseYMD(d.CAEFchVto)
		for _, o := range d.Obs {
			res.Observations = append(res.Observations, fmt.Sprintf("Obs %d: %s", o.Code, o.Msg))
		}
	}
	if !res.Approved && len(res.Observations) == 0 {
		res.Observations = append(res.Observations, "ARCA rechazó el comprobante sin detallar el motivo")
	}
	return res, nil
}

// FEGetVoucher fetches an authorized voucher (FECompConsultar).
func (c *SOAPClient) FEGetVoucher(ctx context.Context, ptoVta, cbteTipo int, nro int64) (*Voucher, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			G struct {
				Concepto     int     `xml:"Concepto"`
				DocTipo      int     `xml:"DocTipo"`
				DocNro       int64   `xml:"DocNro"`
				CbteDesde    int64   `xml:"CbteDesde"`
				CbteFch      string  `xml:"CbteFch"`
				ImpTotal     float64 `xml:"ImpTotal"`
				FchServDesde string  `xml:"FchServDesde"`
				FchServHasta string  `xml:"FchServHasta"`
				FchVtoPago   string  `xml:"FchVtoPago"`
				MonID        string  `xml:"MonId"`
				MonCotiz     float64 `xml:"MonCotiz"`
				Resultado    string  `xml:"Resultado"`
				CodAut       string  `xml:"CodAutorizacion"`
				FchVto       string  `xml:"FchVto"`
				PtoVta       int     `xml:"PtoVta"`
				CbteTipo     int     `xml:"CbteTipo"`
				Asoc         []struct {
					Tipo   int   `xml:"Tipo"`
					PtoVta int   `xml:"PtoVta"`
					Nro    int64 `xml:"Nro"`
					Cuit   int64 `xml:"Cuit"`
				} `xml:"CbtesAsoc>CbteAsoc"`
			} `xml:"ResultGet"`
			feErrors
		} `xml:"FECompConsultarResult"`
	}
	inner := fmt.Sprintf(`%s<FeCompConsReq><CbteTipo>%d</CbteTipo><CbteNro>%d</CbteNro><PtoVta>%d</PtoVta></FeCompConsReq>`, auth, cbteTipo, nro, ptoVta)
	if err := c.feCall(ctx, "FECompConsultar", inner, &r); err != nil {
		return nil, err
	}
	if err := r.R.err(); err != nil {
		return nil, err
	}
	g := r.R.G
	v := &Voucher{
		CbteTipo: cbteTipo, PtoVta: ptoVta, Nro: nro,
		Fecha: parseYMD(g.CbteFch), Concepto: g.Concepto, DocTipo: g.DocTipo, DocNro: g.DocNro,
		Total: g.ImpTotal, MonID: g.MonID, MonCotiz: g.MonCotiz,
		ServDesde: parseYMD(g.FchServDesde), ServHasta: parseYMD(g.FchServHasta), VtoPago: parseYMD(g.FchVtoPago),
		CAE: g.CodAut, CAEVto: parseYMD(g.FchVto), Resultado: g.Resultado,
	}
	for _, a := range g.Asoc {
		v.Asociados = append(v.Asociados, AssociatedVoucher{Tipo: a.Tipo, PtoVta: a.PtoVta, Nro: a.Nro, Cuit: a.Cuit})
	}
	return v, nil
}

// FEPointsOfSale lists the WSFEv1 points of sale.
func (c *SOAPClient) FEPointsOfSale(ctx context.Context) ([]PointOfSale, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			P []struct {
				Nro       int    `xml:"Nro"`
				Emision   string `xml:"EmisionTipo"`
				Bloqueado string `xml:"Bloqueado"`
				FchBaja   string `xml:"FchBaja"`
			} `xml:"ResultGet>PtoVenta"`
			feErrors
		} `xml:"FEParamGetPtosVentaResult"`
	}
	if err := c.feCall(ctx, "FEParamGetPtosVenta", auth, &r); err != nil {
		return nil, err
	}
	out := []PointOfSale{}
	for _, p := range r.R.P {
		out = append(out, PointOfSale{Nro: p.Nro, Tipo: p.Emision, Bloqueado: p.Bloqueado == "S", FchBaja: fchBaja(p.FchBaja)})
	}
	// Error 602 = "sin resultados": not an error for the caller.
	if len(r.R.Errors) > 0 && r.R.Errors[0].Code != 602 {
		return out, r.R.err()
	}
	return out, nil
}

// FECondicionIvaReceptor lists valid receptor IVA conditions for a class (A, B, C).
func (c *SOAPClient) FECondicionIvaReceptor(ctx context.Context, clase string) ([]Param, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			P []struct {
				ID   string `xml:"Id"`
				Desc string `xml:"Desc"`
			} `xml:"ResultGet>CondicionIvaReceptor"`
			feErrors
		} `xml:"FEParamGetCondicionIvaReceptorResult"`
	}
	inner := auth + `<ClaseCmp>` + esc(clase) + `</ClaseCmp>`
	if err := c.feCall(ctx, "FEParamGetCondicionIvaReceptor", inner, &r); err != nil {
		return nil, err
	}
	out := make([]Param, 0, len(r.R.P))
	for _, p := range r.R.P {
		out = append(out, Param{ID: p.ID, Desc: p.Desc})
	}
	return out, r.R.err()
}

// FECotizacion returns ARCA's exchange rate for a currency.
func (c *SOAPClient) FECotizacion(ctx context.Context, monID string) (float64, error) {
	auth, err := c.feAuth(ctx)
	if err != nil {
		return 0, err
	}
	var r struct {
		R struct {
			Cotiz float64 `xml:"ResultGet>MonCotiz"`
			feErrors
		} `xml:"FEParamGetCotizacionResult"`
	}
	if err := c.feCall(ctx, "FEParamGetCotizacion", auth+`<MonId>`+esc(monID)+`</MonId>`, &r); err != nil {
		return 0, err
	}
	return r.R.Cotiz, r.R.err()
}

// ---------------------------------------------------------------- WSFEXv1

type fexErr struct {
	Code int    `xml:"FEXErr>ErrCode"`
	Msg  string `xml:"FEXErr>ErrMsg"`
}

func (e fexErr) err() error {
	if e.Code == 0 {
		return nil
	}
	return &ARCAError{Service: "WSFEXv1", Code: strconv.Itoa(e.Code), Msg: e.Msg}
}

func (c *SOAPClient) fexAuth(ctx context.Context, extra string) (string, error) {
	t, err := c.auth.ticket(ctx, ServiceWSFEX)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`<Auth><Token>%s</Token><Sign>%s</Sign><Cuit>%d</Cuit>%s</Auth>`, esc(t.Token), esc(t.Sign), c.cuit, extra), nil
}

func (c *SOAPClient) fexCall(ctx context.Context, method, inner string, out any) error {
	body := `<` + method + ` xmlns="` + nsFEX + `">` + inner + `</` + method + `>`
	return c.soap.call(ctx, c.ep.WSFEX, nsFEX+method, soap11, body, out)
}

// FEXDummy checks WSFEXv1 availability.
func (c *SOAPClient) FEXDummy(ctx context.Context) (DummyStatus, error) {
	var r struct {
		R DummyStatus `xml:"FEXDummyResult"`
	}
	err := c.fexCall(ctx, "FEXDummy", "", &r)
	return r.R, err
}

// FEXLastVoucher returns the last authorized export voucher number.
func (c *SOAPClient) FEXLastVoucher(ctx context.Context, ptoVta, cbteTipo int) (int64, error) {
	auth, err := c.fexAuth(ctx, fmt.Sprintf(`<Pto_venta>%d</Pto_venta><Cbte_Tipo>%d</Cbte_Tipo>`, ptoVta, cbteTipo))
	if err != nil {
		return 0, err
	}
	var r struct {
		R struct {
			Nro int64 `xml:"FEXResult_LastCMP>Cbte_nro"`
			fexErr
		} `xml:"FEXGetLast_CMPResult"`
	}
	if err := c.fexCall(ctx, "FEXGetLast_CMP", auth, &r); err != nil {
		return 0, err
	}
	return r.R.Nro, r.R.err()
}

func (c *SOAPClient) fexLastID(ctx context.Context) (int64, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return 0, err
	}
	var r struct {
		R struct {
			ID int64 `xml:"FEXResultGet>Id"`
			fexErr
		} `xml:"FEXGetLast_IDResult"`
	}
	if err := c.fexCall(ctx, "FEXGetLast_ID", auth, &r); err != nil {
		return 0, err
	}
	return r.R.ID, r.R.err()
}

// FEXAuthorize requests a CAE for an export voucher (FEXAuthorize).
func (c *SOAPClient) FEXAuthorize(ctx context.Context, req FEXRequest) (*AuthResult, error) {
	lastID, err := c.fexLastID(ctx)
	if err != nil {
		return nil, fmt.Errorf("FEXGetLast_ID: %w", err)
	}
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return nil, err
	}
	mon := req.MonID
	if mon == "" {
		mon = "PES"
	}
	cot := req.MonCotiz
	if mon == "PES" || cot <= 0 {
		cot = 1
	}
	permiso := ""
	if req.TipoExpo == ExpoBienes && req.CbteTipo == CbteFacturaE {
		permiso = "N"
	}

	var b strings.Builder
	b.WriteString(auth)
	b.WriteString(`<Cmp>`)
	fmt.Fprintf(&b, `<Id>%d</Id><Fecha_cbte>%s</Fecha_cbte><Cbte_Tipo>%d</Cbte_Tipo><Punto_vta>%d</Punto_vta><Cbte_nro>%d</Cbte_nro>`,
		lastID+1, ymd(req.Fecha), req.CbteTipo, req.PtoVta, req.Nro)
	fmt.Fprintf(&b, `<Tipo_expo>%d</Tipo_expo><Permiso_existente>%s</Permiso_existente>`, req.TipoExpo, permiso)
	fmt.Fprintf(&b, `<Dst_cmp>%d</Dst_cmp><Cliente>%s</Cliente>`, req.DstPais, esc(req.Cliente))
	if req.CuitPaisCliente != 0 {
		fmt.Fprintf(&b, `<Cuit_pais_cliente>%d</Cuit_pais_cliente>`, req.CuitPaisCliente)
	}
	fmt.Fprintf(&b, `<Domicilio_cliente>%s</Domicilio_cliente>`, esc(req.Domicilio))
	if req.IDImpositivo != "" {
		fmt.Fprintf(&b, `<Id_impositivo>%s</Id_impositivo>`, esc(req.IDImpositivo))
	}
	fmt.Fprintf(&b, `<Moneda_Id>%s</Moneda_Id><Moneda_ctz>%s</Moneda_ctz>`, esc(mon), rate(cot))
	if mon != "PES" {
		b.WriteString(`<CanMisMonExt>N</CanMisMonExt>`)
	}
	if req.ObsComerciales != "" {
		fmt.Fprintf(&b, `<Obs_comerciales>%s</Obs_comerciales>`, esc(req.ObsComerciales))
	}
	fmt.Fprintf(&b, `<Imp_total>%s</Imp_total>`, amount(req.Total))
	if len(req.Asociados) > 0 {
		b.WriteString(`<Cmps_asoc>`)
		for _, a := range req.Asociados {
			fmt.Fprintf(&b, `<Cmp_asoc><Cbte_tipo>%d</Cbte_tipo><Cbte_punto_vta>%d</Cbte_punto_vta><Cbte_nro>%d</Cbte_nro><Cbte_cuit>%d</Cbte_cuit></Cmp_asoc>`, a.Tipo, a.PtoVta, a.Nro, a.Cuit)
		}
		b.WriteString(`</Cmps_asoc>`)
	}
	if req.FormaPago != "" {
		fmt.Fprintf(&b, `<Forma_pago>%s</Forma_pago>`, esc(req.FormaPago))
	}
	if req.Incoterms != "" && req.TipoExpo == ExpoBienes {
		fmt.Fprintf(&b, `<Incoterms>%s</Incoterms>`, esc(req.Incoterms))
	}
	idioma := req.Idioma
	if idioma == 0 {
		idioma = 1
	}
	fmt.Fprintf(&b, `<Idioma_cbte>%d</Idioma_cbte>`, idioma)
	// One item with the whole amount. Unit 7 = "unidades".
	fmt.Fprintf(&b, `<Items><Item><Pro_ds>%s</Pro_ds><Pro_qty>1</Pro_qty><Pro_umed>7</Pro_umed><Pro_precio_uni>%s</Pro_precio_uni><Pro_bonificacion>0</Pro_bonificacion><Pro_total_item>%s</Pro_total_item></Item></Items>`,
		esc(req.Descripcion), rate(req.Total), amount(req.Total))
	// ARCA rechaza Fecha_pago en exportación de bienes y en notas de crédito/débito (error 1673).
	if req.TipoExpo != ExpoBienes && req.CbteTipo == CbteFacturaE && !req.FechaPago.IsZero() {
		fmt.Fprintf(&b, `<Fecha_pago>%s</Fecha_pago>`, ymd(req.FechaPago))
	}
	b.WriteString(`</Cmp>`)

	var r struct {
		R struct {
			A struct {
				Cae        string `xml:"Cae"`
				FchVtoCae  string `xml:"Fch_venc_Cae"`
				FchCbte    string `xml:"Fch_cbte"`
				CbteNro    int64  `xml:"Cbte_nro"`
				Resultado  string `xml:"Resultado"`
				MotivosObs string `xml:"Motivos_Obs"`
			} `xml:"FEXResultAuth"`
			fexErr
		} `xml:"FEXAuthorizeResult"`
	}
	if err := c.fexCall(ctx, "FEXAuthorize", b.String(), &r); err != nil {
		return nil, err
	}
	res := &AuthResult{Nro: req.Nro, Fecha: req.Fecha}
	if r.R.Code != 0 {
		res.Observations = append(res.Observations, fmt.Sprintf("Error %d: %s", r.R.Code, r.R.Msg))
	}
	a := r.R.A
	res.Approved = a.Resultado == "A"
	res.CAE = a.Cae
	res.CAEVto = parseYMD(a.FchVtoCae)
	if a.MotivosObs != "" {
		res.Observations = append(res.Observations, a.MotivosObs)
	}
	if !res.Approved && len(res.Observations) == 0 {
		res.Observations = append(res.Observations, "ARCA rechazó el comprobante sin detallar el motivo")
	}
	return res, nil
}

// FEXGetVoucher fetches an authorized export voucher (FEXGetCMP).
func (c *SOAPClient) FEXGetVoucher(ctx context.Context, ptoVta, cbteTipo int, nro int64) (*Voucher, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			G struct {
				FechaCbte string  `xml:"Fecha_cbte"`
				TipoExpo  int     `xml:"Tipo_expo"`
				DstCmp    float64 `xml:"Dst_cmp"`
				Cliente   string  `xml:"Cliente"`
				Domicilio string  `xml:"Domicilio_cliente"`
				CuitPais  int64   `xml:"Cuit_pais_cliente"`
				IDImpos   string  `xml:"Id_impositivo"`
				Idioma    int     `xml:"Idioma_cbte"`
				Asoc      []struct {
					Tipo   int   `xml:"Cbte_tipo"`
					PtoVta int   `xml:"Cbte_punto_vta"`
					Nro    int64 `xml:"Cbte_nro"`
					Cuit   int64 `xml:"Cbte_cuit"`
				} `xml:"Cmps_asoc>Cmp_asoc"`
				MonedaID  string  `xml:"Moneda_Id"`
				MonedaCtz float64 `xml:"Moneda_ctz"`
				ImpTotal  float64 `xml:"Imp_total"`
				Items     []struct {
					Ds string `xml:"Pro_ds"`
				} `xml:"Items>Item"`
				FchVtoCae string `xml:"Fch_venc_Cae"`
				Cae       string `xml:"Cae"`
				Resultado string `xml:"Resultado"`
				FechaPago string `xml:"Fecha_pago"`
			} `xml:"FEXResultGet"`
			fexErr
		} `xml:"FEXGetCMPResult"`
	}
	// En FEXGetCMP el campo es Cbte_tipo (minúscula); con Cbte_Tipo ARCA lo
	// ignora y responde ErrCode 0 sin FEXResultGet.
	inner := fmt.Sprintf(`%s<Cmp><Cbte_tipo>%d</Cbte_tipo><Punto_vta>%d</Punto_vta><Cbte_nro>%d</Cbte_nro></Cmp>`, auth, cbteTipo, ptoVta, nro)
	if err := c.fexCall(ctx, "FEXGetCMP", inner, &r); err != nil {
		return nil, err
	}
	if err := r.R.err(); err != nil {
		return nil, err
	}
	g := r.R.G
	if g.Cae == "" && g.FechaCbte == "" {
		return nil, fmt.Errorf("ARCA no devolvió el comprobante %d-%d-%d", cbteTipo, ptoVta, nro)
	}
	v := &Voucher{
		CbteTipo: cbteTipo, PtoVta: ptoVta, Nro: nro,
		Fecha: parseYMD(g.FechaCbte), Concepto: g.TipoExpo, Cliente: g.Cliente, Domicilio: g.Domicilio,
		DstPais: int(g.DstCmp), Total: g.ImpTotal, MonID: g.MonedaID, MonCotiz: g.MonedaCtz,
		VtoPago: parseYMD(g.FechaPago), CAE: g.Cae, CAEVto: parseYMD(g.FchVtoCae), Resultado: g.Resultado,
		CuitPais: g.CuitPais, IDImpositivo: g.IDImpos, Idioma: g.Idioma,
	}
	for _, a := range g.Asoc {
		v.Asociados = append(v.Asociados, AssociatedVoucher{Tipo: a.Tipo, PtoVta: a.PtoVta, Nro: a.Nro, Cuit: a.Cuit})
	}
	if len(g.Items) > 0 {
		v.Desc = g.Items[0].Ds
	}
	return v, nil
}

// FEXPointsOfSale lists export points of sale.
func (c *SOAPClient) FEXPointsOfSale(ctx context.Context) ([]PointOfSale, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			P []struct {
				Nro       int    `xml:"Pve_Nro"`
				Bloqueado string `xml:"Pve_Bloqueado"`
				FchBaja   string `xml:"Pve_FchBaja"`
			} `xml:"FEXResultGet>ClsFEXResponse_PtoVenta"`
			fexErr
		} `xml:"FEXGetPARAM_PtoVentaResult"`
	}
	if err := c.fexCall(ctx, "FEXGetPARAM_PtoVenta", auth, &r); err != nil {
		return nil, err
	}
	out := []PointOfSale{}
	for _, p := range r.R.P {
		out = append(out, PointOfSale{Nro: p.Nro, Tipo: "FEEWS", Bloqueado: p.Bloqueado == "S", FchBaja: fchBaja(p.FchBaja)})
	}
	return out, r.R.err()
}

// FEXCountries lists destination countries.
func (c *SOAPClient) FEXCountries(ctx context.Context) ([]Param, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			P []struct {
				ID   string `xml:"DST_Codigo"`
				Desc string `xml:"DST_Ds"`
			} `xml:"FEXResultGet>ClsFEXResponse_DST_pais"`
			fexErr
		} `xml:"FEXGetPARAM_DST_paisResult"`
	}
	if err := c.fexCall(ctx, "FEXGetPARAM_DST_pais", auth, &r); err != nil {
		return nil, err
	}
	out := make([]Param, 0, len(r.R.P))
	for _, p := range r.R.P {
		out = append(out, Param{ID: strings.TrimSpace(p.ID), Desc: strings.TrimSpace(p.Desc)})
	}
	return out, r.R.err()
}

// FEXCountryCUITs lists the generic CUITs per country (persona física/jurídica).
func (c *SOAPClient) FEXCountryCUITs(ctx context.Context) ([]Param, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return nil, err
	}
	var r struct {
		R struct {
			P []struct {
				ID   string `xml:"DST_CUIT"`
				Desc string `xml:"DST_Ds"`
			} `xml:"FEXResultGet>ClsFEXResponse_DST_cuit"`
			fexErr
		} `xml:"FEXGetPARAM_DST_CUITResult"`
	}
	if err := c.fexCall(ctx, "FEXGetPARAM_DST_CUIT", auth, &r); err != nil {
		return nil, err
	}
	out := make([]Param, 0, len(r.R.P))
	for _, p := range r.R.P {
		out = append(out, Param{ID: strings.TrimSpace(p.ID), Desc: strings.TrimSpace(p.Desc)})
	}
	return out, r.R.err()
}

// FEXCotizacion returns the customs exchange rate for a currency.
func (c *SOAPClient) FEXCotizacion(ctx context.Context, monID string) (float64, error) {
	auth, err := c.fexAuth(ctx, "")
	if err != nil {
		return 0, err
	}
	var r struct {
		R struct {
			Ctz float64 `xml:"FEXResultGet>Mon_ctz"`
			fexErr
		} `xml:"FEXGetPARAM_CtzResult"`
	}
	if err := c.fexCall(ctx, "FEXGetPARAM_Ctz", auth+`<Mon_id>`+esc(monID)+`</Mon_id>`, &r); err != nil {
		return 0, err
	}
	return r.R.Ctz, r.R.err()
}

// ---------------------------------------------------------------- Padrón

// GetPersona queries ws_sr_constancia_inscripcion getPersona_v2.
func (c *SOAPClient) GetPersona(ctx context.Context, cuit int64) (*Persona, error) {
	t, err := c.auth.ticket(ctx, ServicePadron)
	if err != nil {
		return nil, err
	}
	body := fmt.Sprintf(`<a5:getPersona_v2 xmlns:a5="%s"><token>%s</token><sign>%s</sign><cuitRepresentada>%d</cuitRepresentada><idPersona>%d</idPersona></a5:getPersona_v2>`,
		nsPadron, esc(t.Token), esc(t.Sign), c.cuit, cuit)

	type actividad struct {
		Desc    string `xml:"descripcionActividad"`
		ID      int64  `xml:"idActividad"`
		Orden   int    `xml:"orden"`
		Periodo string `xml:"periodo"`
	}
	type impuesto struct {
		Desc    string `xml:"descripcionImpuesto"`
		ID      int    `xml:"idImpuesto"`
		Estado  string `xml:"estadoImpuesto"`
		Periodo string `xml:"periodo"`
	}
	var r struct {
		P struct {
			G struct {
				ID          int64  `xml:"idPersona"`
				Nombre      string `xml:"nombre"`
				Apellido    string `xml:"apellido"`
				RazonSocial string `xml:"razonSocial"`
				Tipo        string `xml:"tipoPersona"`
				Estado      string `xml:"estadoClave"`
				Dom         struct {
					Direccion string `xml:"direccion"`
					Localidad string `xml:"localidad"`
					Provincia string `xml:"descripcionProvincia"`
					CP        string `xml:"codPostal"`
				} `xml:"domicilioFiscal"`
				Car []struct {
					ID      int    `xml:"idCaracterizacion"`
					Desc    string `xml:"descripcionCaracterizacion"`
					Periodo string `xml:"periodo"`
				} `xml:"caracterizacion"`
			} `xml:"datosGenerales"`
			RG struct {
				Act []actividad `xml:"actividad"`
				Imp []impuesto  `xml:"impuesto"`
			} `xml:"datosRegimenGeneral"`
			Mono *struct {
				Cat struct {
					Desc    string `xml:"descripcionCategoria"`
					ID      int    `xml:"idCategoria"`
					Periodo string `xml:"periodo"`
				} `xml:"categoriaMonotributo"`
				ActMono actividad   `xml:"actividadMonotributista"`
				Act     []actividad `xml:"actividad"`
				Imp     []impuesto  `xml:"impuesto"`
			} `xml:"datosMonotributo"`
			ErrConst []string `xml:"errorConstancia>error"`
			ErrMono  []string `xml:"errorMonotributo>error"`
		} `xml:"personaReturn"`
	}
	if err := c.soap.call(ctx, c.ep.Padron, "", soap11, body, &r); err != nil {
		return nil, fmt.Errorf("padrón: %w", err)
	}
	g := r.P.G
	p := &Persona{
		CUIT: g.ID, TipoPersona: g.Tipo, EstadoClave: g.Estado,
		Domicilio: strings.TrimSpace(g.Dom.Direccion), Localidad: g.Dom.Localidad, Provincia: g.Dom.Provincia, CodPostal: g.Dom.CP,
		FetchedAt: time.Now(),
	}
	p.Nombre = strings.TrimSpace(g.RazonSocial)
	if p.Nombre == "" {
		p.Nombre = strings.TrimSpace(g.Nombre + " " + g.Apellido)
	}
	for _, c := range g.Car {
		p.Caracterizac = append(p.Caracterizac, Caracterizac{ID: c.ID, Desc: c.Desc, Periodo: c.Periodo})
	}
	acts, imps := r.P.RG.Act, r.P.RG.Imp
	if m := r.P.Mono; m != nil {
		p.Monotributo = &MonoData{
			Categoria:     categoryLetter(m.Cat.Desc),
			DescCategoria: m.Cat.Desc,
			IDCategoria:   m.Cat.ID,
			Periodo:       m.Cat.Periodo,
			ActividadDesc: m.ActMono.Desc,
			ActividadID:   m.ActMono.ID,
		}
		acts = append(acts, m.Act...)
		imps = append(imps, m.Imp...)
	}
	for _, a := range acts {
		p.Actividades = append(p.Actividades, Actividad{ID: a.ID, Desc: a.Desc, Orden: a.Orden, Periodo: a.Periodo})
	}
	for _, i := range imps {
		p.Impuestos = append(p.Impuestos, Impuesto{ID: i.ID, Desc: i.Desc, Estado: i.Estado, Periodo: i.Periodo})
	}
	p.Errores = append(r.P.ErrConst, r.P.ErrMono...)
	return p, nil
}

// categoryLetter extracts "D" from descriptions such as "D LOCACIONES DE SERVICIOS".
func categoryLetter(desc string) string {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return ""
	}
	f := strings.Fields(desc)[0]
	if len(f) == 1 && f[0] >= 'A' && f[0] <= 'K' {
		return f
	}
	if strings.HasPrefix(strings.ToUpper(desc), "CATEGORIA ") && len(f) > 0 {
		parts := strings.Fields(desc)
		if len(parts) > 1 {
			return parts[1]
		}
	}
	return ""
}

// ---------------------------------------------------------------- Ventanilla Electrónica

func (c *SOAPClient) veAuth(ctx context.Context) (string, error) {
	t, err := c.auth.ticket(ctx, ServiceVE)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`<authRequest><typ1:token>%s</typ1:token><typ1:sign>%s</typ1:sign><typ1:cuitRepresentada>%d</typ1:cuitRepresentada></authRequest>`,
		esc(t.Token), esc(t.Sign), c.cuit), nil
}

type veItem struct {
	ID           int64  `xml:"idComunicacion"`
	FechaPub     string `xml:"fechaPublicacion"`
	FechaVto     string `xml:"fechaVencimiento"`
	Sistema      int    `xml:"sistemaPublicador"`
	SistemaDesc  string `xml:"sistemaPublicadorDesc"`
	Estado       int    `xml:"estado"`
	EstadoDesc   string `xml:"estadoDesc"`
	Asunto       string `xml:"asunto"`
	Prioridad    int    `xml:"prioridad"`
	TieneAdjunto bool   `xml:"tieneAdjunto"`
	Mensaje      string `xml:"mensaje"`
	MensajeAlt   string `xml:"Mensaje"`
	Adjuntos     []struct {
		Filename string `xml:"filename"`
	} `xml:"adjuntos>adjunto"`
}

func (v veItem) toMessage() VEMessage {
	m := VEMessage{
		ID: v.ID, FechaVto: v.FechaVto, Sistema: v.Sistema, SistemaDesc: strings.TrimSpace(v.SistemaDesc),
		Estado: v.Estado, EstadoDesc: v.EstadoDesc, Asunto: strings.TrimSpace(v.Asunto), Prioridad: v.Prioridad,
		TieneAdjunto: v.TieneAdjunto || len(v.Adjuntos) > 0, Mensaje: v.Mensaje,
	}
	if m.Mensaje == "" {
		m.Mensaje = v.MensajeAlt
	}
	for _, layout := range []string{"2006-01-02 15:04:05.0", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(v.FechaPub), ArgentinaTZ); err == nil {
			m.FechaPub = t
			break
		}
	}
	for _, a := range v.Adjuntos {
		m.Adjuntos = append(m.Adjuntos, a.Filename)
	}
	return m
}

// VEList queries communications (consultarComunicaciones). It does not mark
// them as read.
func (c *SOAPClient) VEList(ctx context.Context, f VEFilter) (*VEPage, error) {
	auth, err := c.veAuth(ctx)
	if err != nil {
		return nil, err
	}
	var fb strings.Builder
	if f.Estado != 0 {
		fmt.Fprintf(&fb, `<estado>%d</estado>`, f.Estado)
	}
	fmt.Fprintf(&fb, `<fechaDesde>%s</fechaDesde>`, f.Desde.Format("2006-01-02"))
	if !f.Hasta.IsZero() {
		fmt.Fprintf(&fb, `<fechaHasta>%s</fechaHasta>`, f.Hasta.Format("2006-01-02"))
	}
	if f.Pagina > 0 {
		fmt.Fprintf(&fb, `<pagina>%d</pagina>`, f.Pagina)
	}
	if f.PorPag > 0 {
		fmt.Fprintf(&fb, `<resultadosPorPagina>%d</resultadosPorPagina>`, f.PorPag)
	}
	body := fmt.Sprintf(`<typ:consultarComunicaciones xmlns:typ="%s" xmlns:typ1="%s">%s<filter>%s</filter></typ:consultarComunicaciones>`,
		nsVETyp, nsVECore, auth, fb.String())
	var r struct {
		R struct {
			Pagina       int      `xml:"pagina"`
			TotalPaginas int      `xml:"totalPaginas"`
			TotalItems   int      `xml:"totalItems"`
			Items        []veItem `xml:"items>ComunicacionSimplificada"`
		} `xml:"RespuestaPaginada"`
	}
	if err := c.soap.call(ctx, c.ep.VE, "", soap12, body, &r); err != nil {
		return nil, fmt.Errorf("ventanilla electrónica: %w", err)
	}
	page := &VEPage{Pagina: r.R.Pagina, TotalPaginas: r.R.TotalPaginas, TotalItems: r.R.TotalItems}
	for _, it := range r.R.Items {
		page.Items = append(page.Items, it.toMessage())
	}
	return page, nil
}

// VEConsume reads one communication (consumirComunicacion). ARCA records it
// as read.
func (c *SOAPClient) VEConsume(ctx context.Context, id int64) (*VEMessage, error) {
	auth, err := c.veAuth(ctx)
	if err != nil {
		return nil, err
	}
	body := fmt.Sprintf(`<typ:consumirComunicacion xmlns:typ="%s" xmlns:typ1="%s">%s<idComunicacion>%d</idComunicacion><incluirAdjuntos>false</incluirAdjuntos></typ:consumirComunicacion>`,
		nsVETyp, nsVECore, auth, id)
	var r struct {
		C veItem `xml:"Comunicacion"`
	}
	if err := c.soap.call(ctx, c.ep.VE, "", soap12, body, &r); err != nil {
		return nil, fmt.Errorf("ventanilla electrónica: %w", err)
	}
	m := r.C.toMessage()
	return &m, nil
}

// fchBaja normalizes a point of sale's deregistration date: WSFEv1 sends the
// literal "NULL" for active points of sale.
func fchBaja(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "NULL") {
		return ""
	}
	return s
}
