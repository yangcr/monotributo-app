package arca

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"sync"
	"time"
)

// MockClient is an in-memory fake of ARCA used with ARCA_ENV=mock. It keeps
// authorized vouchers in memory and seeds a year of history so that the UI
// can be exercised without certificates.
type MockClient struct {
	cuit int64

	mu       sync.Mutex
	vouchers map[string]*Voucher // key: tipo-pto-nro
	last     map[string]int64    // key: tipo-pto
	messages []VEMessage
}

var _ Client = (*MockClient)(nil)

// Mock points of sale.
const (
	MockPtoVtaC = 2
	MockPtoVtaE = 3
)

// NewMockClient returns a seeded fake.
func NewMockClient(cuit int64) *MockClient {
	m := &MockClient{cuit: cuit, vouchers: map[string]*Voucher{}, last: map[string]int64{}}
	m.seed()
	return m
}

func vkey(tipo, pto int, nro int64) string { return fmt.Sprintf("%d-%d-%d", tipo, pto, nro) }
func lkey(tipo, pto int) string            { return fmt.Sprintf("%d-%d", tipo, pto) }

func (m *MockClient) add(v *Voucher) {
	m.vouchers[vkey(v.CbteTipo, v.PtoVta, v.Nro)] = v
	if v.Nro > m.last[lkey(v.CbteTipo, v.PtoVta)] {
		m.last[lkey(v.CbteTipo, v.PtoVta)] = v.Nro
	}
}

func (m *MockClient) seed() {
	r := rand.New(rand.NewPCG(42, 7))
	now := time.Now().In(ArgentinaTZ)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, ArgentinaTZ).AddDate(0, -11, 0)
	nro := int64(0)
	for i := 0; i < 11; i++ {
		month := start.AddDate(0, i, 0)
		if i == 3 || i == 8 { // a couple of months without invoices
			continue
		}
		usd := 1700 + r.Float64()*900
		ctz := 1050 + float64(i)*35
		nro++
		day := month.AddDate(0, 0, r.IntN(4))
		m.add(&Voucher{
			CbteTipo: CbteFacturaE, PtoVta: MockPtoVtaE, Nro: nro, Fecha: day, Concepto: ExpoServicios,
			Cliente: "Northwind Labs LLC", Domicilio: "500 Market St, San Francisco, CA", DstPais: 212,
			Total: round2(usd), MonID: "DOL", MonCotiz: ctz, VtoPago: day.AddDate(0, 0, 15),
			CAE: fmt.Sprintf("7%013d", r.Int64N(1e13)), CAEVto: day.AddDate(0, 0, 10), Resultado: "A",
			Desc: "Servicios de desarrollo de software",
		})
	}
	for i, amt := range []float64{185000, 92000, 240000} {
		d := now.AddDate(0, -i*2-1, -3)
		m.add(&Voucher{
			CbteTipo: CbteFacturaC, PtoVta: MockPtoVtaC, Nro: int64(i + 1), Fecha: d, Concepto: ConceptoServicios,
			DocTipo: DocConsumidorFinal, Total: amt, MonID: "PES", MonCotiz: 1,
			ServDesde: d, ServHasta: d, VtoPago: d.AddDate(0, 0, 10),
			CAE: fmt.Sprintf("7%013d", r.Int64N(1e13)), CAEVto: d.AddDate(0, 0, 10), Resultado: "A",
		})
	}

	pub := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	m.messages = []VEMessage{
		{ID: 90000001, FechaPub: pub(4), Sistema: 107, SistemaDesc: "Sistema Registral", Estado: 1, EstadoDesc: "Comunicacion No Leida", Asunto: "Recategorización: recordá verificar tu categoría", Prioridad: 2, Mensaje: "Te recordamos que en febrero corresponde la recategorización semestral del Régimen Simplificado. Verificá tus ingresos de los últimos 12 meses."},
		{ID: 90000002, FechaPub: pub(18), Sistema: 1, SistemaDesc: "Sistema Ventanilla Electrónica", Estado: 1, EstadoDesc: "Comunicacion No Leida", Asunto: "Se le informa que el Prestador de Servicio Postal", Prioridad: 3, TieneAdjunto: true, Mensaje: "Se le informa que el Prestador de Servicio Postal ha registrado novedades sobre una pieza a su nombre."},
		{ID: 90000003, FechaPub: pub(70), Sistema: 1, SistemaDesc: "Sistema Ventanilla Electrónica", Estado: 2, EstadoDesc: "Comunicacion Leida", Asunto: "Se le informa que el Prestador de Servicio Postal", Prioridad: 3, Mensaje: "Se le informa que el Prestador de Servicio Postal ha registrado novedades sobre una pieza a su nombre."},
		{ID: 90000004, FechaPub: pub(160), Sistema: 64, SistemaDesc: "Información Tributaria", Estado: 2, EstadoDesc: "Comunicacion Leida", Asunto: "Nos contactamos para informarte novedades del Monotributo", Prioridad: 3, Mensaje: "Actualización de montos y categorías vigentes del Régimen Simplificado para Pequeños Contribuyentes."},
		{ID: 90000005, FechaPub: pub(300), Sistema: 1, SistemaDesc: "Sistema Ventanilla Electrónica", Estado: 2, EstadoDesc: "Comunicacion Leida", Asunto: "Actualización de datos de contacto", Prioridad: 3, Mensaje: "Recordá mantener actualizado tu domicilio fiscal electrónico."},
	}
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// Env returns EnvMock.
func (m *MockClient) Env() Env { return EnvMock }

func ok() DummyStatus { return DummyStatus{AppServer: "OK", DbServer: "OK", AuthServer: "OK"} }

// FEDummy always succeeds.
func (m *MockClient) FEDummy(context.Context) (DummyStatus, error) { return ok(), nil }

// FEXDummy always succeeds.
func (m *MockClient) FEXDummy(context.Context) (DummyStatus, error) { return ok(), nil }

// FELastVoucher returns the last seeded/issued number.
func (m *MockClient) FELastVoucher(_ context.Context, pto, tipo int) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last[lkey(tipo, pto)], nil
}

// FEXLastVoucher returns the last seeded/issued export number.
func (m *MockClient) FEXLastVoucher(ctx context.Context, pto, tipo int) (int64, error) {
	return m.FELastVoucher(ctx, pto, tipo)
}

func (m *MockClient) authorize(v *Voucher) *AuthResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	if want := m.last[lkey(v.CbteTipo, v.PtoVta)] + 1; v.Nro != want {
		return &AuthResult{Observations: []string{fmt.Sprintf("Error 10016: el número de comprobante debe ser %d", want)}}
	}
	v.CAE = fmt.Sprintf("7%013d", rand.Int64N(1e13))
	v.CAEVto = v.Fecha.AddDate(0, 0, 10)
	v.Resultado = "A"
	m.add(v)
	return &AuthResult{Approved: true, CAE: v.CAE, CAEVto: v.CAEVto, Nro: v.Nro, Fecha: v.Fecha,
		Observations: []string{"Comprobante simulado (ARCA_ENV=mock): no tiene validez fiscal"}}
}

// FEAuthorize simulates FECAESolicitar.
func (m *MockClient) FEAuthorize(_ context.Context, r FERequest) (*AuthResult, error) {
	if r.Total <= 0 {
		return &AuthResult{Observations: []string{"Error 10048: el importe total debe ser mayor a 0"}}, nil
	}
	return m.authorize(&Voucher{
		CbteTipo: r.CbteTipo, PtoVta: r.PtoVta, Nro: r.Nro, Fecha: r.Fecha, Concepto: r.Concepto,
		DocTipo: r.DocTipo, DocNro: r.DocNro, Total: r.Total, MonID: r.MonID, MonCotiz: r.MonCotiz,
		ServDesde: r.ServDesde, ServHasta: r.ServHasta, VtoPago: r.VtoPago,
	}), nil
}

// FEXAuthorize simulates FEXAuthorize.
func (m *MockClient) FEXAuthorize(_ context.Context, r FEXRequest) (*AuthResult, error) {
	if r.Total <= 0 {
		return &AuthResult{Observations: []string{"Error 1600: el importe total debe ser mayor a 0"}}, nil
	}
	return m.authorize(&Voucher{
		CbteTipo: r.CbteTipo, PtoVta: r.PtoVta, Nro: r.Nro, Fecha: r.Fecha, Concepto: r.TipoExpo,
		Cliente: r.Cliente, Domicilio: r.Domicilio, DstPais: r.DstPais, Total: r.Total, MonID: r.MonID,
		MonCotiz: r.MonCotiz, VtoPago: r.FechaPago, Desc: r.Descripcion,
	}), nil
}

var errNotFound = &ARCAError{Service: "mock", Code: "602", Msg: "No existen datos en nuestros registros para los parametros ingresados"}

// FEGetVoucher returns a stored voucher.
func (m *MockClient) FEGetVoucher(_ context.Context, pto, tipo int, nro int64) (*Voucher, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.vouchers[vkey(tipo, pto, nro)]
	if !ok {
		return nil, errNotFound
	}
	c := *v
	return &c, nil
}

// FEXGetVoucher returns a stored export voucher.
func (m *MockClient) FEXGetVoucher(ctx context.Context, pto, tipo int, nro int64) (*Voucher, error) {
	return m.FEGetVoucher(ctx, pto, tipo, nro)
}

// FEPointsOfSale returns one RECE point of sale.
func (m *MockClient) FEPointsOfSale(context.Context) ([]PointOfSale, error) {
	return []PointOfSale{{Nro: MockPtoVtaC, Tipo: "CAE - RECE"}}, nil
}

// FEXPointsOfSale returns one export point of sale.
func (m *MockClient) FEXPointsOfSale(context.Context) ([]PointOfSale, error) {
	return []PointOfSale{{Nro: MockPtoVtaE, Tipo: "FEEWS"}}, nil
}

// FECondicionIvaReceptor returns the class C conditions.
func (m *MockClient) FECondicionIvaReceptor(context.Context, string) ([]Param, error) {
	return []Param{
		{ID: "1", Desc: "IVA Responsable Inscripto"},
		{ID: "4", Desc: "IVA Sujeto Exento"},
		{ID: "5", Desc: "Consumidor Final"},
		{ID: "6", Desc: "Responsable Monotributo"},
		{ID: "7", Desc: "Sujeto No Categorizado"},
		{ID: "8", Desc: "Proveedor del Exterior"},
		{ID: "9", Desc: "Cliente del Exterior"},
		{ID: "10", Desc: "IVA Liberado – Ley N° 19.640"},
		{ID: "13", Desc: "Monotributista Social"},
		{ID: "15", Desc: "IVA No Alcanzado"},
		{ID: "16", Desc: "Monotributo Trabajador Independiente Promovido"},
	}, nil
}

var mockRates = map[string]float64{"DOL": 1450.5, "060": 1690.25}

// FECotizacion returns a fixed rate.
func (m *MockClient) FECotizacion(_ context.Context, mon string) (float64, error) {
	if r, ok := mockRates[mon]; ok {
		return r, nil
	}
	return 1, nil
}

// FEXCotizacion returns a fixed rate.
func (m *MockClient) FEXCotizacion(ctx context.Context, mon string) (float64, error) {
	return m.FECotizacion(ctx, mon)
}

// FEXCountries returns a subset of destination countries.
func (m *MockClient) FEXCountries(context.Context) ([]Param, error) {
	return []Param{
		{ID: "200", Desc: "ARGENTINA"}, {ID: "202", Desc: "BOLIVIA"}, {ID: "203", Desc: "BRASIL"},
		{ID: "204", Desc: "CANADA"}, {ID: "208", Desc: "CHILE"}, {ID: "212", Desc: "ESTADOS UNIDOS"},
		{ID: "218", Desc: "MEXICO"}, {ID: "221", Desc: "PARAGUAY"}, {ID: "222", Desc: "PERU"},
		{ID: "225", Desc: "URUGUAY"}, {ID: "410", Desc: "ESPAÑA"}, {ID: "426", Desc: "REINO UNIDO"},
		{ID: "438", Desc: "ALEMANIA,REP.FED."}, {ID: "412", Desc: "FRANCIA"},
	}, nil
}

// FEXCountryCUITs returns a subset of generic country CUITs.
func (m *MockClient) FEXCountryCUITs(context.Context) ([]Param, error) {
	return []Param{
		{ID: "55000002126", Desc: "ESTADOS UNIDOS - Jurídica"}, {ID: "50000002124", Desc: "ESTADOS UNIDOS - Física"},
		{ID: "55000002258", Desc: "URUGUAY - Jurídica"}, {ID: "50000002256", Desc: "URUGUAY - Física"},
		{ID: "55000004102", Desc: "ESPAÑA - Jurídica"}, {ID: "50000004100", Desc: "ESPAÑA - Física"},
		{ID: "55000000050", Desc: "BRASIL - Jurídica"}, {ID: "50000000059", Desc: "BRASIL - Física"},
		{ID: "55000004463", Desc: "REINO UNIDO - Jurídica"}, {ID: "55000004382", Desc: "ALEMANIA, REP. FED. - Jurídica"},
	}, nil
}

// GetPersona returns a fixed monotributista.
func (m *MockClient) GetPersona(_ context.Context, cuit int64) (*Persona, error) {
	return &Persona{
		CUIT: cuit, Nombre: "CONTRIBUYENTE DE PRUEBA", TipoPersona: "FISICA", EstadoClave: "ACTIVO",
		Domicilio: "AV CORRIENTES 1234 PISO 5", Localidad: "CIUDAD AUTONOMA BUENOS AIRES", Provincia: "CIUDAD AUTONOMA BUENOS AIRES", CodPostal: "1043",
		Monotributo: &MonoData{Categoria: "D", DescCategoria: "D LOCACIONES DE SERVICIOS", IDCategoria: 23, Periodo: "202608",
			ActividadDesc: "SERVICIOS DE CONSULTORES EN INFORMÁTICA Y SUMINISTROS DE PROGRAMAS DE INFORMÁTICA", ActividadID: 620100},
		Actividades: []Actividad{{ID: 620100, Desc: "SERVICIOS DE CONSULTORES EN INFORMÁTICA Y SUMINISTROS DE PROGRAMAS DE INFORMÁTICA", Orden: 1, Periodo: "202203"}},
		Impuestos:   []Impuesto{{ID: 20, Desc: "MONOTRIBUTO", Estado: "AC", Periodo: "202203"}, {ID: 21, Desc: "MONOTRIBUTO AUTONOMO", Estado: "AC", Periodo: "202203"}},
		FetchedAt:   time.Now(),
	}, nil
}

// VEList filters the seeded messages.
func (m *MockClient) VEList(_ context.Context, f VEFilter) (*VEPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []VEMessage{}
	for _, msg := range m.messages {
		if msg.FechaPub.Before(f.Desde) || (!f.Hasta.IsZero() && msg.FechaPub.After(f.Hasta.AddDate(0, 0, 1))) {
			continue
		}
		if f.Estado != 0 && msg.Estado != f.Estado {
			continue
		}
		c := msg
		c.Mensaje = ""
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FechaPub.After(out[j].FechaPub) })
	return &VEPage{Pagina: 1, TotalPaginas: 1, TotalItems: len(out), Items: out}, nil
}

// VEConsume marks a seeded message as read and returns it.
func (m *MockClient) VEConsume(_ context.Context, id int64) (*VEMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.messages {
		if m.messages[i].ID == id {
			m.messages[i].Estado, m.messages[i].EstadoDesc = 2, "Comunicacion Leida"
			c := m.messages[i]
			return &c, nil
		}
	}
	return nil, errors.New("la comunicación no existe")
}
