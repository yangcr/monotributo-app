const ars = new Intl.NumberFormat("es-AR", { style: "currency", currency: "ARS", minimumFractionDigits: 2 });
const arsCompact = new Intl.NumberFormat("es-AR", { notation: "compact", maximumFractionDigits: 1 });
const num2 = new Intl.NumberFormat("es-AR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

export const fmtARS = (v: number) => ars.format(v);
export const fmtARS0 = (v: number) => "$ " + Math.round(v).toLocaleString("es-AR");
export const fmtCompact = (v: number) => "$ " + arsCompact.format(v);
export const fmtNum = (v: number) => num2.format(v);

export const monedaSymbol: Record<string, string> = { PES: "$", DOL: "US$", "060": "€" };
export const monedaName: Record<string, string> = { PES: "Pesos", DOL: "Dólares", "060": "Euros" };

export function fmtMoney(v: number, moneda: string) {
  return `${monedaSymbol[moneda] ?? moneda} ${num2.format(v)}`;
}

/** "2026-12-06" -> "06/12/2026" */
export function fmtDate(iso: string | undefined | null) {
  if (!iso) return "—";
  const [y, m, d] = iso.slice(0, 10).split("-");
  return `${d}/${m}/${y}`;
}

const MESES = ["ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"];
const MESES_LARGOS = ["enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"];

/** "2026-12" -> "dic 26" */
export function fmtMonth(ym: string) {
  const [y, m] = ym.split("-");
  return `${MESES[Number(m) - 1]} ${y.slice(2)}`;
}

/** "2026-12-21" -> "21 de diciembre" */
export function fmtDayLong(iso: string) {
  const [, m, d] = iso.split("-");
  return `${Number(d)} de ${MESES_LARGOS[Number(m) - 1]}`;
}

export function fmtDateTime(iso: string | undefined | null) {
  if (!iso) return "—";
  const d = new Date(iso);
  return d.toLocaleString("es-AR", { dateStyle: "short", timeStyle: "short" });
}

export function timeAgo(iso: string | undefined | null) {
  if (!iso) return "nunca";
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 60) return "hace instantes";
  if (s < 3600) return `hace ${Math.floor(s / 60)} min`;
  if (s < 86400) return `hace ${Math.floor(s / 3600)} h`;
  return `hace ${Math.floor(s / 86400)} días`;
}

export function fmtCUIT(n: number | string) {
  const s = String(n).padStart(11, "0");
  return `${s.slice(0, 2)}-${s.slice(2, 10)}-${s.slice(10)}`;
}

/** Today in Argentina as YYYY-MM-DD. */
export function todayAR() {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "America/Argentina/Buenos_Aires" }).format(new Date());
}

export function addDays(iso: string, days: number) {
  const d = new Date(iso + "T12:00:00");
  d.setDate(d.getDate() + days);
  return d.toISOString().slice(0, 10);
}

export const CBTE_NAMES: Record<number, string> = {
  11: "Factura C",
  12: "Nota de Débito C",
  13: "Nota de Crédito C",
  19: "Factura E",
  20: "Nota de Débito E",
  21: "Nota de Crédito E",
};

export const CBTE_LETTER: Record<number, string> = { 11: "C", 12: "C", 13: "C", 19: "E", 20: "E", 21: "E" };

export const isCredit = (tipo: number) => tipo === 13 || tipo === 21;

export function cbteNumber(pto: number, nro: number) {
  return `${String(pto).padStart(5, "0")}-${String(nro).padStart(8, "0")}`;
}

export const DOC_TIPOS: Record<number, string> = { 80: "CUIT", 86: "CUIL", 96: "DNI", 99: "Consumidor final" };

/**
 * Parses an amount typed the Argentine way or the plain way:
 * "1.234,56", "1234,56", "1234.56", and "400.000" (dots as thousands
 * separators when every group after the first has three digits).
 */
export function parseAmount(s: string): number {
  const t = s.trim().replace(/[$\s]/g, "");
  if (!t) return NaN;
  let v: number;
  if (t.includes(",")) v = Number(t.replace(/\./g, "").replace(",", "."));
  else if (/^\d{1,3}(\.\d{3})+$/.test(t)) v = Number(t.replace(/\./g, ""));
  else v = Number(t);
  return Number.isFinite(v) ? v : NaN;
}
