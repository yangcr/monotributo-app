// Typed client for the Go backend.

export type Env = "mock" | "homo" | "prod";

export interface Param {
  id: string;
  desc: string;
}

export interface Invoice {
  id: number;
  source: "app" | "arca" | "pdf";
  kind: "C" | "E";
  cbteTipo: number;
  ptoVta: number;
  nro: number;
  fecha: string;
  concepto: number;
  docTipo: number;
  docNro: number;
  condIva: number;
  cliente: string;
  domicilio: string;
  paisDst: number;
  paisDesc: string;
  cuitPais: number;
  idImpositivo: string;
  idioma: number;
  descripcion: string;
  moneda: string;
  cotizacion: number;
  total: number;
  totalArs: number;
  servDesde: string;
  servHasta: string;
  vtoPago: string;
  cae: string;
  caeVto: string;
  assocId?: number;
  observaciones: string;
  createdAt: string;
}

export interface InvoiceDetail extends Invoice {
  qrUrl: string;
  hasCredit: boolean;
  assoc?: Invoice;
  emisor: {
    cuit: number;
    razonSocial: string;
    domicilio: string;
    ingresosBrutos: string;
    inicioActividades: string;
    condicionIva: string;
  };
}

export interface Category {
  letra: string;
  topeAnual: number;
  impuestoServicios: number;
  impuestoBienes: number;
  sipa: number;
  obraSocial: number;
  totalServicios: number;
  totalBienes: number;
}

export interface CategoryStatus {
  letra: string;
  fuente: "padron" | "manual" | "ninguna";
  categoria?: Category;
  facturado12m: number;
  desde: string;
  hasta: string;
  porcentaje: number;
  disponible: number;
  sugerida: string;
  excluido: boolean;
  cuota: number;
  tablaVigencia: string;
  tablaFuente: string;
  recategorizacion: string;
  promedioMensual: number;
}

export interface MonthStat {
  month: string;
  app: number;
  external: number;
  total: number;
}

export interface Persona {
  cuit: number;
  nombre: string;
  tipoPersona: string;
  estadoClave: string;
  domicilio: string;
  localidad: string;
  provincia: string;
  codPostal: string;
  monotributo?: {
    categoria: string;
    descCategoria: string;
    idCategoria: number;
    periodo: string;
    actividadDesc: string;
    actividadId: number;
  };
  actividades: { id: number; desc: string; orden: number; periodo: string }[] | null;
  impuestos: { id: number; desc: string; estado: string; periodo: string }[] | null;
  caracterizaciones?: { id: number; desc: string; periodo: string }[];
  errores?: string[];
  fetchedAt: string;
}

export interface CuotaPayment {
  period: string;
  paidAt: string;
  amount: number;
  note: string;
}

export interface Cuota {
  period: string;
  label: string;
  vencimiento: string;
  monto: number;
  estado: "pagada" | "pendiente" | "vencida";
  diasRestan: number;
  pago?: CuotaPayment;
}

export interface CuotasSummary {
  categoria: string;
  cuotaActual: number;
  items: Cuota[];
  proxima?: Cuota;
  adeudado: number;
  vencidas: number;
  fuente: string;
}

export interface Action {
  level: "info" | "warn" | "danger";
  title: string;
  body: string;
  link?: string;
}

export interface Settings {
  razonSocial: string;
  domicilioComercial: string;
  ingresosBrutos: string;
  inicioActividades: string;
  ptoVtaC: number;
  ptoVtaE: number;
  actividad: "servicios" | "bienes";
  categoriaManual: string;
  cuotaDesde: string;
}

export interface Dashboard {
  env: Env;
  profile: Persona | null;
  profileError?: string;
  category: CategoryStatus;
  months: MonthStat[];
  latest: Invoice[];
  cuotas: CuotasSummary;
  actions: Action[];
  unreadMail: number;
  lastInvoiceSync: string;
  settings: Settings;
}

export interface SavedClient {
  id: number;
  name: string;
  kind: "AR" | "EXT";
  docTipo: number;
  docNro: number;
  condIva: number;
  domicilio: string;
  paisDst: number;
  cuitPais: number;
  idImpositivo: string;
  moneda: string;
  idioma: number;
  descripcion: string;
  lastUsedAt: string | null;
}

export interface AuthResult {
  approved: boolean;
  cae: string;
  caeVto: string;
  nro: number;
  observations: string[] | null;
}

export interface EmitResult {
  invoice?: Invoice;
  result: AuthResult;
}

export interface MailMessage {
  id: number;
  fechaPublicacion: string;
  fechaVencimiento?: string;
  sistema: number;
  sistemaDesc: string;
  estado: number;
  estadoDesc: string;
  asunto: string;
  prioridad: number;
  tieneAdjunto: boolean;
  mensaje?: string;
  adjuntos?: string[];
}

export interface PointOfSale {
  nro: number;
  tipo: string;
  bloqueado: boolean;
  fchBaja?: string;
}

export interface ImportResult {
  imported: number;
  duplicates: number;
  errors: number;
  items: { file: string; status: "imported" | "duplicate" | "error"; message?: string; invoiceId?: number; label?: string }[];
}

/** An expense item of the "¿cuánto facturar?" calculator. */
export interface CalcRow {
  id: string;
  label: string;
  default?: number;
  persist: boolean;
  kind?: "monotributo";
}

export interface CategoryTable {
  validFrom: string;
  source: string;
  fetchedAt?: string;
  categories: Category[];
}

export interface TableStatus {
  validFrom: string;
  source: string;
  fromArca: boolean;
  fetchedAt?: string;
  lastError?: string;
  lastTry?: string;
  autoUpdate: boolean;
}

export interface ArcaStatus {
  env: Env;
  cuit: number;
  readOnly?: boolean;
  tabla?: TableStatus;
  cert?: { configured: boolean; subject?: string; alias?: string; cuit?: string; notAfter?: string; error?: string };
  wsfe: { appServer?: string; dbServer?: string; authServer?: string; error?: string };
  wsfex: { appServer?: string; dbServer?: string; authServer?: string; error?: string };
}

export class ApiError extends Error {
  status: number;
  data: unknown;
  constructor(status: number, message: string, data?: unknown) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: "same-origin",
    headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => null);
  if (res.status === 401 && path !== "/api/login") onUnauthorized?.();
  // 422 carries a rejected-by-ARCA result that the caller wants to read.
  if (!res.ok && res.status !== 422) {
    throw new ApiError(res.status, (data && (data as { error?: string }).error) || res.statusText, data);
  }
  return data as T;
}

const qs = (p: Record<string, string | number | undefined>) => {
  const s = new URLSearchParams();
  for (const [k, v] of Object.entries(p)) if (v !== undefined && v !== "") s.set(k, String(v));
  const str = s.toString();
  return str ? `?${str}` : "";
};

export const api = {
  session: () => request<{ authenticated: boolean; authEnabled: boolean; env: Env; readOnly?: boolean }>("GET", "/api/session"),
  login: (password: string) => request<{ authenticated: boolean }>("POST", "/api/login", { password }),
  logout: () => request("POST", "/api/logout"),

  dashboard: () => request<Dashboard>("GET", "/api/dashboard"),
  profile: (refresh = false) => request<Persona>("GET", `/api/profile${refresh ? "?refresh=1" : ""}`),
  billing: () => request<{ months: MonthStat[]; total: number; desde: string; hasta: string }>("GET", "/api/billing"),

  invoices: (f: { desde?: string; hasta?: string; kind?: string; q?: string; limit?: number } = {}) => request<Invoice[]>("GET", `/api/invoices${qs(f)}`),
  invoice: (id: number) => request<InvoiceDetail>("GET", `/api/invoices/${id}`),
  emit: (body: unknown) => request<EmitResult>("POST", "/api/invoices", body),
  creditNote: (id: number) => request<EmitResult>("POST", `/api/invoices/${id}/credit-note`),
  syncInvoices: () => request<{ imported: number; errors: string[] }>("POST", "/api/invoices/sync"),
  categoryTable: () => request<{ table: CategoryTable; status: TableStatus }>("GET", "/api/monotributo/tabla"),
  refreshCategoryTable: () => request<TableStatus>("POST", "/api/monotributo/tabla"),
  calculator: () => request<{ rows: CalcRow[]; values: Record<string, number> }>("GET", "/api/calculator"),
  saveCalculatorRows: (rows: CalcRow[]) => request<{ rows: CalcRow[]; values: Record<string, number> }>("PUT", "/api/calculator/rows", { rows }),
  /** Merges changed amounts (null removes one). keepalive lets it finish while the page unloads. */
  patchCalculator: async (values: Record<string, number | null>, keepalive = false) => {
    const r = await fetch("/api/calculator", {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      credentials: "same-origin",
      body: JSON.stringify({ values }),
      keepalive,
    });
    if (!r.ok) throw new Error(`No se pudo guardar la calculadora (${r.status})`);
  },
  importInvoices: (files: { name: string; data: string }[]) => request<ImportResult>("POST", "/api/invoices/import", { files }),

  countries: () => request<Param[]>("GET", "/api/params/countries"),
  countryCuits: () => request<Param[]>("GET", "/api/params/country-cuits"),
  condIva: () => request<Param[]>("GET", "/api/params/cond-iva"),
  cotizacion: (kind: string, moneda: string) => request<{ moneda: string; cotizacion: number }>("GET", `/api/params/cotizacion${qs({ kind, moneda })}`),
  pointsOfSale: () => request<{ c?: PointOfSale[]; e?: PointOfSale[]; errorC?: string; errorE?: string }>("GET", "/api/params/points-of-sale"),

  clients: () => request<SavedClient[]>("GET", "/api/clients"),
  saveClient: (c: Partial<SavedClient>) => (c.id ? request<SavedClient>("PUT", `/api/clients/${c.id}`, c) : request<SavedClient>("POST", "/api/clients", c)),
  deleteClient: (id: number) => request("DELETE", `/api/clients/${id}`),

  cuotas: () => request<CuotasSummary>("GET", "/api/cuotas"),
  payCuota: (period: string, p: Partial<CuotaPayment> = {}) => request<CuotasSummary>("POST", `/api/cuotas/${period}/pay`, p),
  unpayCuota: (period: string) => request<CuotasSummary>("DELETE", `/api/cuotas/${period}/pay`),

  mailbox: (estado = 0) => request<{ items: MailMessage[]; lastSync: string }>("GET", `/api/mailbox${qs({ estado: estado || undefined })}`),
  syncMailbox: () => request<{ fetched: number }>("POST", "/api/mailbox/sync"),
  readMail: (id: number) => request<MailMessage>("POST", `/api/mailbox/${id}/read`),

  settings: () => request<Settings>("GET", "/api/settings"),
  saveSettings: (s: Settings) => request<Settings>("PUT", "/api/settings", s),
  arcaStatus: () => request<ArcaStatus>("GET", "/api/arca/status"),
};
