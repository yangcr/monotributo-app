package arca

import (
	"context"
	"time"
)

// Comprobante types used by a monotributista.
const (
	CbteFacturaC     = 11
	CbteNotaDebitoC  = 12
	CbteNotaCreditoC = 13
	CbteFacturaE     = 19
	CbteNotaDebitoE  = 20
	CbteNotaCreditoE = 21
)

// Concepto (WSFEv1).
const (
	ConceptoProductos = 1
	ConceptoServicios = 2
	ConceptoAmbos     = 3
)

// Document types (WSFEv1 FEParamGetTiposDoc).
const (
	DocCUIT            = 80
	DocCUIL            = 86
	DocDNI             = 96
	DocConsumidorFinal = 99
)

// Tipo de exportación (WSFEXv1).
const (
	ExpoBienes    = 1
	ExpoServicios = 2
	ExpoOtros     = 4
)

// Client is everything the app needs from ARCA. It is implemented by the real
// SOAP client and by an in-memory fake (EnvMock).
type Client interface {
	Env() Env

	// WSFEv1 (Factura C)
	FEDummy(ctx context.Context) (DummyStatus, error)
	FELastVoucher(ctx context.Context, ptoVta, cbteTipo int) (int64, error)
	FEAuthorize(ctx context.Context, req FERequest) (*AuthResult, error)
	FEGetVoucher(ctx context.Context, ptoVta, cbteTipo int, nro int64) (*Voucher, error)
	FEPointsOfSale(ctx context.Context) ([]PointOfSale, error)
	FECondicionIvaReceptor(ctx context.Context, clase string) ([]Param, error)
	FECotizacion(ctx context.Context, monID string) (float64, error)

	// WSFEXv1 (Factura E)
	FEXDummy(ctx context.Context) (DummyStatus, error)
	FEXLastVoucher(ctx context.Context, ptoVta, cbteTipo int) (int64, error)
	FEXAuthorize(ctx context.Context, req FEXRequest) (*AuthResult, error)
	FEXGetVoucher(ctx context.Context, ptoVta, cbteTipo int, nro int64) (*Voucher, error)
	FEXPointsOfSale(ctx context.Context) ([]PointOfSale, error)
	FEXCountries(ctx context.Context) ([]Param, error)
	FEXCountryCUITs(ctx context.Context) ([]Param, error)
	FEXCotizacion(ctx context.Context, monID string) (float64, error)

	// ws_sr_constancia_inscripcion
	GetPersona(ctx context.Context, cuit int64) (*Persona, error)

	// Ventanilla Electrónica
	VEList(ctx context.Context, f VEFilter) (*VEPage, error)
	// VEConsume reads a communication. ARCA records the read: this has the
	// legal effect of a notification.
	VEConsume(ctx context.Context, id int64) (*VEMessage, error)
}

// DummyStatus is the health of a service's app/db/auth servers.
type DummyStatus struct {
	AppServer  string `json:"appServer"`
	DbServer   string `json:"dbServer"`
	AuthServer string `json:"authServer"`
}

// Param is a generic id/description pair returned by FE*GetParam methods.
type Param struct {
	ID   string `json:"id"`
	Desc string `json:"desc"`
}

// PointOfSale is a punto de venta enabled for web services.
type PointOfSale struct {
	Nro       int    `json:"nro"`
	Tipo      string `json:"tipo"`
	Bloqueado bool   `json:"bloqueado"`
	FchBaja   string `json:"fchBaja,omitempty"`
}

// AssociatedVoucher references a voucher being credited/debited.
type AssociatedVoucher struct {
	Tipo   int
	PtoVta int
	Nro    int64
	Cuit   int64
	Fecha  time.Time
}

// FERequest is one Factura/Nota C to authorize through WSFEv1.
type FERequest struct {
	PtoVta        int
	CbteTipo      int
	Nro           int64
	Concepto      int
	DocTipo       int
	DocNro        int64
	CondIVARecept int
	Fecha         time.Time
	Total         float64
	ServDesde     time.Time
	ServHasta     time.Time
	VtoPago       time.Time
	MonID         string
	MonCotiz      float64
	Asociados     []AssociatedVoucher
}

// FEXRequest is one Factura/Nota E to authorize through WSFEXv1.
type FEXRequest struct {
	PtoVta          int
	CbteTipo        int
	Nro             int64
	Fecha           time.Time
	TipoExpo        int
	DstPais         int
	Cliente         string
	CuitPaisCliente int64
	Domicilio       string
	IDImpositivo    string
	MonID           string
	MonCotiz        float64
	Total           float64
	Descripcion     string
	Idioma          int
	FechaPago       time.Time
	FormaPago       string
	Incoterms       string
	ObsComerciales  string
	Asociados       []AssociatedVoucher
}

// AuthResult is the outcome of an authorization request.
type AuthResult struct {
	Approved     bool      `json:"approved"`
	CAE          string    `json:"cae"`
	CAEVto       time.Time `json:"caeVto"`
	Nro          int64     `json:"nro"`
	Fecha        time.Time `json:"fecha"`
	Observations []string  `json:"observations"`
	Raw          string    `json:"-"`
}

// Voucher is an authorized voucher fetched back from ARCA.
type Voucher struct {
	CbteTipo  int
	PtoVta    int
	Nro       int64
	Fecha     time.Time
	Concepto  int
	DocTipo   int
	DocNro    int64
	Cliente   string
	Domicilio string
	DstPais   int
	Total     float64
	MonID     string
	MonCotiz  float64
	ServDesde time.Time
	ServHasta time.Time
	VtoPago   time.Time
	CAE       string
	CAEVto    time.Time
	Desc      string
	Resultado string

	// Factura E
	CuitPais     int64
	IDImpositivo string
	Idioma       int

	// Notas de crédito: comprobantes que anulan.
	Asociados []AssociatedVoucher
}

// Persona is the subset of getPersona_v2 the app uses.
type Persona struct {
	CUIT         int64          `json:"cuit"`
	Nombre       string         `json:"nombre"`
	TipoPersona  string         `json:"tipoPersona"`
	EstadoClave  string         `json:"estadoClave"`
	Domicilio    string         `json:"domicilio"`
	Localidad    string         `json:"localidad"`
	Provincia    string         `json:"provincia"`
	CodPostal    string         `json:"codPostal"`
	Monotributo  *MonoData      `json:"monotributo,omitempty"`
	Actividades  []Actividad    `json:"actividades"`
	Impuestos    []Impuesto     `json:"impuestos"`
	Errores      []string       `json:"errores,omitempty"`
	FetchedAt    time.Time      `json:"fetchedAt"`
	Caracterizac []Caracterizac `json:"caracterizaciones,omitempty"`
}

// MonoData is the monotributo section of the padrón.
type MonoData struct {
	Categoria     string `json:"categoria"`
	DescCategoria string `json:"descCategoria"`
	IDCategoria   int    `json:"idCategoria"`
	Periodo       string `json:"periodo"`
	ActividadDesc string `json:"actividadDesc"`
	ActividadID   int64  `json:"actividadId"`
}

// Actividad is an economic activity of the taxpayer.
type Actividad struct {
	ID      int64  `json:"id"`
	Desc    string `json:"desc"`
	Orden   int    `json:"orden"`
	Periodo string `json:"periodo"`
}

// Impuesto is a tax the taxpayer is registered in.
type Impuesto struct {
	ID      int    `json:"id"`
	Desc    string `json:"desc"`
	Estado  string `json:"estado"`
	Periodo string `json:"periodo"`
}

// Caracterizac is a "caracterización" of the taxpayer.
type Caracterizac struct {
	ID      int    `json:"id"`
	Desc    string `json:"desc"`
	Periodo string `json:"periodo"`
}

// VEFilter filters Ventanilla Electrónica communications. The service only
// accepts windows of at most 31 days within the last 360 days.
type VEFilter struct {
	Desde  time.Time
	Hasta  time.Time
	Estado int // 0 = todos, 1 = no leída, 2 = leída
	Pagina int
	PorPag int
}

// VEPage is a page of communications.
type VEPage struct {
	Pagina       int
	TotalPaginas int
	TotalItems   int
	Items        []VEMessage
}

// VEMessage is one Ventanilla Electrónica communication.
type VEMessage struct {
	ID           int64     `json:"id"`
	FechaPub     time.Time `json:"fechaPublicacion"`
	FechaVto     string    `json:"fechaVencimiento,omitempty"`
	Sistema      int       `json:"sistema"`
	SistemaDesc  string    `json:"sistemaDesc"`
	Estado       int       `json:"estado"`
	EstadoDesc   string    `json:"estadoDesc"`
	Asunto       string    `json:"asunto"`
	Prioridad    int       `json:"prioridad"`
	TieneAdjunto bool      `json:"tieneAdjunto"`
	Mensaje      string    `json:"mensaje,omitempty"`
	Adjuntos     []string  `json:"adjuntos,omitempty"`
}
