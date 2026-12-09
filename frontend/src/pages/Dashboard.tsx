import { Link } from "react-router-dom";
import { AlertTriangle, ArrowRight, ArrowUpRight, CalendarClock, CheckCircle2, Info, Plus, RefreshCw, TrendingUp, XCircle } from "lucide-react";
import { api, type Action, type Dashboard as D } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { cbteNumber, CBTE_NAMES, fmtARS0, fmtCUIT, fmtDate, fmtDayLong, fmtMoney, isCredit, timeAgo } from "../lib/format";
import { cn, ErrorBox, Loading, Meter, useToast } from "../components/ui";
import { BillingChart, ChartLegend } from "../components/BillingChart";
import { receptorLabel } from "../components/InvoiceTable";
import { useState } from "react";

function Kpi({
  label,
  value,
  sub,
  tone = "text",
}: {
  label: string;
  value: string;
  sub?: React.ReactNode;
  tone?: "text" | "green" | "yellow" | "red" | "peach";
}) {
  const color = { text: "text-text", green: "text-green", yellow: "text-yellow", red: "text-red", peach: "text-peach" }[tone];
  return (
    <div className="card card-pad relative overflow-hidden">
      <div className="text-xs font-medium uppercase tracking-wider text-overlay1">{label}</div>
      <div className={cn("num mt-2 text-2xl font-semibold", color)}>{value}</div>
      {sub && <div className="mt-1 text-xs text-subtext0">{sub}</div>}
    </div>
  );
}

const ACTION_ICON = { info: Info, warn: AlertTriangle, danger: XCircle };
const ACTION_COLOR = { info: "text-blue border-blue", warn: "text-peach border-peach", danger: "text-red border-red" };

function ActionCard({ a }: { a: Action }) {
  const Icon = ACTION_ICON[a.level];
  const body = (
    <div className={cn("card flex gap-3 border-l-2 p-4 transition", ACTION_COLOR[a.level].split(" ")[1], a.link && "hover:bg-surface0/40")}>
      <Icon size={18} className={cn("mt-0.5 shrink-0", ACTION_COLOR[a.level].split(" ")[0])} />
      <div className="min-w-0 flex-1 text-sm">
        <div className="font-medium">{a.title}</div>
        <div className="mt-0.5 text-subtext0">{a.body}</div>
      </div>
      {a.link && <ArrowRight size={16} className="mt-0.5 shrink-0 text-overlay1" />}
    </div>
  );
  return a.link ? <Link to={a.link}>{body}</Link> : body;
}

export default function Dashboard() {
  const { data, error, loading, reload } = useAsync(api.dashboard);
  const toast = useToast();
  const [busy, setBusy] = useState(false);

  if (loading && !data) return <Loading />;
  if (error && !data) return <ErrorBox error={error} onRetry={reload} />;
  const d = data as D;
  const cat = d.category;
  const prox = d.cuotas?.proxima;

  const refresh = async () => {
    setBusy(true);
    try {
      await api.profile(true);
      const r = await api.syncInvoices();
      toast("ok", r.imported ? `Se importaron ${r.imported} comprobantes de ARCA` : "Datos actualizados");
      if (r.errors?.length) toast("danger", r.errors[0]);
      await reload();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const payProx = async () => {
    if (!prox) return;
    try {
      await api.payCuota(prox.period);
      toast("ok", `Cuota de ${prox.label} marcada como pagada`);
      reload();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <div className="text-sm text-subtext0">Hola{d.profile?.nombre ? "," : ""}</div>
          <h1 className="text-2xl font-semibold tracking-tight">{d.profile?.nombre ?? "Tu monotributo"}</h1>
          <div className="num mt-1 text-sm text-overlay1">CUIT {fmtCUIT(d.profile?.cuit ?? 0)}</div>
        </div>
        <div className="flex items-center gap-2">
          <span className="hidden text-xs text-overlay1 sm:inline">Sincronizado {timeAgo(d.lastInvoiceSync)}</span>
          <button className="btn-ghost" onClick={refresh} disabled={busy}>
            <RefreshCw size={15} className={cn(busy && "animate-spin")} /> Actualizar
          </button>
          <Link to="/facturacion/nueva" className="btn-primary">
            <Plus size={16} /> Nueva factura
          </Link>
        </div>
      </div>

      {d.profileError && (
        <div className="rounded-lg border border-yellow/30 bg-yellow/5 px-4 py-2.5 text-sm text-subtext1">
          <span className="text-yellow">Padrón no disponible:</span> {d.profileError}
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Kpi label="Facturado 12 meses" value={fmtARS0(cat.facturado12m)} sub={`${fmtDate(cat.desde)} → ${fmtDate(cat.hasta)}`} tone="green" />
        <Kpi
          label="Disponible en categoría"
          value={cat.categoria ? fmtARS0(Math.max(0, cat.disponible)) : "—"}
          sub={cat.categoria ? `${cat.porcentaje.toFixed(1)}% del tope cat. ${cat.letra}` : "Categoría desconocida"}
          tone={cat.porcentaje >= 100 ? "red" : cat.porcentaje >= 80 ? "peach" : "text"}
        />
        <Kpi
          label="Cuota mensual"
          value={cat.cuota ? fmtARS0(cat.cuota) : "—"}
          sub={cat.letra ? `Categoría ${cat.letra} · ${d.settings.actividad}` : undefined}
        />
        <Kpi
          label="Promedio mensual"
          value={fmtARS0(cat.promedioMensual)}
          sub={
            <span className="inline-flex items-center gap-1">
              <TrendingUp size={12} /> meses con facturación
            </span>
          }
        />
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <div className="space-y-6 xl:col-span-2">
          {/* Category + billing */}
          <section className="card overflow-hidden">
            <div className="grid-bg border-b border-surface0 p-5">
              <div className="flex flex-wrap items-start justify-between gap-4">
                <div>
                  <div className="text-xs uppercase tracking-wider text-overlay1">Categoría</div>
                  <div className="mt-1 flex items-baseline gap-2">
                    <span className="text-4xl font-bold text-mauve">{cat.letra || "?"}</span>
                    <span className="text-sm text-subtext0">Monotributo</span>
                    {cat.fuente === "manual" && <span className="chip bg-surface0 text-subtext0">manual</span>}
                  </div>
                </div>
                <div className="text-right">
                  <div className="text-xs uppercase tracking-wider text-overlay1">Tope anual</div>
                  <div className="num mt-1 text-lg font-semibold">{cat.categoria ? fmtARS0(cat.categoria.topeAnual) : "—"}</div>
                  <Link to="/categorias" className="text-xs text-overlay1 hover:text-mauve hover:underline">
                    Tabla vigente desde {fmtDate(cat.tablaVigencia)} · ver categorías
                  </Link>
                </div>
              </div>
              <div className="mt-5">
                <div className="mb-2 flex items-baseline justify-between text-sm">
                  <span>
                    <span className="num text-lg font-semibold">{fmtARS0(cat.facturado12m)}</span>
                    <span className="text-subtext0"> facturados en los últimos 12 meses</span>
                  </span>
                  <span className="num text-subtext1">{cat.porcentaje.toFixed(1)}%</span>
                </div>
                <Meter value={cat.porcentaje} className="h-2.5" />
                <div className="mt-2 flex flex-wrap justify-between gap-2 text-xs text-overlay1">
                  <span>
                    Próxima recategorización: <span className="text-subtext1">{fmtDate(cat.recategorizacion)}</span>
                  </span>
                  {cat.sugerida && cat.sugerida !== cat.letra && (
                    <span className="text-peach">Según lo facturado te correspondería la categoría {cat.sugerida}</span>
                  )}
                  {cat.excluido && <span className="text-red">Superás el tope de la categoría K</span>}
                </div>
              </div>
            </div>
            <div className="p-5">
              <div className="mb-3 flex items-center justify-between">
                <h2 className="font-medium">Facturación mensual</h2>
                <Link to="/facturacion" className="flex items-center gap-1 text-xs text-blue hover:underline">
                  Ver más <ArrowUpRight size={13} />
                </Link>
              </div>
              <BillingChart
                months={d.months}
                average={cat.promedioMensual}
                monthlyCap={cat.categoria ? cat.categoria.topeAnual / 12 : undefined}
                height={220}
              />
              <div className="mt-3">
                <ChartLegend hasCap={!!cat.categoria} />
              </div>
            </div>
          </section>

          {/* Vencimientos + deudas */}
          <div className="grid gap-6 md:grid-cols-2">
            <section className="card card-pad">
              <div className="mb-4 flex items-center justify-between">
                <h2 className="flex items-center gap-2 font-medium">
                  <CalendarClock size={17} className="text-sky" /> Vencimientos
                </h2>
                <Link to="/deudas" className="text-xs text-blue hover:underline">
                  Calendario
                </Link>
              </div>
              {prox ? (
                <div className="rounded-lg border border-surface0 bg-mantle p-4">
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <div className="font-medium">Monotributo</div>
                      <div className="text-xs text-subtext0">Cuota de {prox.label}</div>
                    </div>
                    <div className="text-right">
                      <div className={cn("text-sm font-semibold", prox.diasRestan < 0 ? "text-red" : prox.diasRestan <= 5 ? "text-peach" : "text-text")}>
                        {prox.diasRestan < 0
                          ? `Venció hace ${-prox.diasRestan} días`
                          : prox.diasRestan === 0
                            ? "Vence hoy"
                            : `Vence en ${prox.diasRestan} días`}
                      </div>
                      <div className="text-xs text-overlay1">{fmtDayLong(prox.vencimiento)}</div>
                    </div>
                  </div>
                  <div className="mt-3 flex items-center justify-between">
                    <span className="num text-lg font-semibold">{fmtARS0(prox.monto)}</span>
                    <button className="btn-ghost py-1.5 text-xs" onClick={payProx}>
                      <CheckCircle2 size={14} /> Ya la pagué
                    </button>
                  </div>
                </div>
              ) : (
                <div className="flex items-center gap-3 rounded-lg border border-green/30 bg-green/5 p-4 text-sm">
                  <CheckCircle2 className="text-green" size={18} /> Todas las cuotas registradas están pagas.
                </div>
              )}
            </section>

            <section className="card card-pad">
              <div className="mb-4 flex items-center justify-between">
                <h2 className="font-medium">Deudas con ARCA</h2>
                <Link to="/deudas" className="text-xs text-blue hover:underline">
                  Ver más
                </Link>
              </div>
              {d.cuotas.vencidas > 0 ? (
                <div className="rounded-lg border border-red/30 bg-red/5 p-4">
                  <div className="text-sm text-subtext1">
                    {d.cuotas.vencidas} cuota{d.cuotas.vencidas > 1 ? "s" : ""} vencida{d.cuotas.vencidas > 1 ? "s" : ""} sin registrar pago
                  </div>
                  <div className="num mt-1 text-2xl font-semibold text-red">{fmtARS0(d.cuotas.adeudado)}</div>
                </div>
              ) : (
                <div className="flex items-start gap-3 rounded-lg border border-green/30 bg-green/5 p-4">
                  <CheckCircle2 className="mt-0.5 text-green" size={18} />
                  <div>
                    <div className="font-medium">Estás al día</div>
                    <div className="text-sm text-subtext0">No hay cuotas vencidas sin pagar.</div>
                  </div>
                </div>
              )}
              <p className="mt-3 text-xs text-overlay1">Seguimiento local de cuotas: ARCA no ofrece un web service de cuenta corriente.</p>
            </section>
          </div>
        </div>

        {/* Right column */}
        <div className="space-y-6">
          <section>
            <h2 className="mb-1 text-lg font-semibold">Acciones requeridas</h2>
            <p className="mb-3 text-sm text-subtext0">Lo que necesita tu atención hoy.</p>
            <div className="space-y-2.5">
              {d.actions.length ? (
                d.actions.map((a, i) => <ActionCard key={i} a={a} />)
              ) : (
                <div className="card flex items-center gap-3 p-4 text-sm">
                  <CheckCircle2 size={18} className="text-green" /> Nada pendiente. ¡Todo en orden!
                </div>
              )}
            </div>
          </section>

          <section className="card">
            <div className="flex items-center justify-between border-b border-surface0 px-5 py-4">
              <h2 className="font-medium">Últimas facturas</h2>
              <Link to="/facturacion" className="text-xs text-blue hover:underline">
                Ver todas
              </Link>
            </div>
            <ul>
              {d.latest.map((i) => (
                <li key={i.id} className="border-b border-surface0/60 last:border-0">
                  <Link to={`/facturacion/${i.id}`} className="flex items-center justify-between gap-3 px-5 py-3 hover:bg-surface0/30">
                    <div className="min-w-0">
                      <div className="truncate text-sm font-medium">{CBTE_NAMES[i.cbteTipo]}</div>
                      <div className="truncate text-xs text-overlay1">
                        <span className="num">{fmtDate(i.fecha)}</span> · {receptorLabel(i)}
                      </div>
                    </div>
                    <div className="text-right">
                      <div className={cn("num text-sm font-medium", isCredit(i.cbteTipo) && "text-red")}>
                        {isCredit(i.cbteTipo) ? "−" : ""}
                        {fmtMoney(i.total, i.moneda)}
                      </div>
                      <div className="num text-[11px] text-overlay0">{cbteNumber(i.ptoVta, i.nro)}</div>
                    </div>
                  </Link>
                </li>
              ))}
              {!d.latest.length && <li className="px-5 py-8 text-center text-sm text-subtext0">Sin comprobantes todavía.</li>}
            </ul>
            <div className="border-t border-surface0 px-5 py-3">
              <Link to="/facturacion/nueva" className="flex items-center gap-1.5 text-sm text-blue hover:underline">
                <Plus size={15} /> Nueva factura
              </Link>
            </div>
          </section>
        </div>
      </div>
    </div>
  );
}
