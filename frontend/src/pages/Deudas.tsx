import { useState } from "react";
import { CheckCircle2, ExternalLink, Undo2 } from "lucide-react";
import { api, type CuotasSummary } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { fmtARS, fmtARS0, fmtDate } from "../lib/format";
import { Alert, cn, ErrorBox, Field, Loading, PageHeader, useToast } from "../components/ui";

const ESTADO_STYLE = {
  pagada: "bg-green/15 text-green",
  pendiente: "bg-yellow/15 text-yellow",
  vencida: "bg-red/15 text-red",
};

export default function Deudas() {
  const cuotas = useAsync(api.cuotas);
  const dash = useAsync(api.dashboard);
  const toast = useToast();
  const [desde, setDesde] = useState<string | null>(null);

  if (cuotas.loading && !cuotas.data) return <Loading />;
  if (cuotas.error || !cuotas.data) return <ErrorBox error={cuotas.error ?? ""} onRetry={cuotas.reload} />;
  const c = cuotas.data as CuotasSummary;
  const cat = dash.data?.category.categoria;
  const servicios = dash.data?.settings.actividad !== "bienes";

  const act = async (fn: () => Promise<CuotasSummary>, msg: string) => {
    try {
      cuotas.setData(await fn());
      toast("ok", msg);
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    }
  };

  const saveDesde = async () => {
    if (!dash.data || desde === null) return;
    try {
      await api.saveSettings({ ...dash.data.settings, cuotaDesde: desde });
      toast("ok", "Período inicial actualizado");
      setDesde(null);
      cuotas.reload();
      dash.reload();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Deudas con ARCA" subtitle="Tus cuotas de monotributo, vencimientos y lo que queda por pagar." />

      <Alert kind="info" title="Seguimiento local">
        ARCA no ofrece un web service público de cuenta corriente ni de generación de VEP para monotributistas. El estado de acá se basa en los pagos que
        registrás. Para ver tu deuda oficial o generar un VEP, entrá al{" "}
        <a className="text-blue underline" href="https://monotributo.afip.gob.ar/" target="_blank" rel="noreferrer">
          Portal Monotributo de ARCA
        </a>
        .
      </Alert>

      <div className="grid gap-4 md:grid-cols-3">
        <div className={cn("card card-pad", c.adeudado > 0 && "border-red/40")}>
          <div className="text-xs uppercase tracking-wider text-overlay1">Adeudado (según tus registros)</div>
          <div className={cn("num mt-2 text-3xl font-semibold", c.adeudado > 0 ? "text-red" : "text-green")}>{fmtARS0(c.adeudado)}</div>
          <div className="mt-1 text-xs text-subtext0">
            {c.vencidas ? `${c.vencidas} cuota(s) vencida(s) sin pago registrado` : "Sin cuotas vencidas"}
          </div>
        </div>
        <div className="card card-pad">
          <div className="text-xs uppercase tracking-wider text-overlay1">Cuota mensual · cat. {c.categoria || "?"}</div>
          <div className="num mt-2 text-3xl font-semibold">{c.cuotaActual ? fmtARS0(c.cuotaActual) : "—"}</div>
          {cat && (
            <div className="num mt-2 space-y-0.5 text-xs text-subtext0">
              <div className="flex justify-between">
                <span>Impuesto integrado</span>
                <span>{fmtARS(servicios ? cat.impuestoServicios : cat.impuestoBienes)}</span>
              </div>
              <div className="flex justify-between">
                <span>Aportes SIPA</span>
                <span>{fmtARS(cat.sipa)}</span>
              </div>
              <div className="flex justify-between">
                <span>Obra social</span>
                <span>{fmtARS(cat.obraSocial)}</span>
              </div>
            </div>
          )}
        </div>
        <div className="card card-pad">
          <div className="text-xs uppercase tracking-wider text-overlay1">Próximo vencimiento</div>
          {c.proxima ? (
            <>
              <div className="num mt-2 text-3xl font-semibold">{fmtDate(c.proxima.vencimiento)}</div>
              <div className={cn("mt-1 text-xs", c.proxima.diasRestan < 0 ? "text-red" : "text-subtext0")}>
                Cuota de {c.proxima.label} ·{" "}
                {c.proxima.diasRestan < 0 ? `venció hace ${-c.proxima.diasRestan} días` : `faltan ${c.proxima.diasRestan} días`}
              </div>
            </>
          ) : (
            <div className="mt-2 flex items-center gap-2 text-green">
              <CheckCircle2 size={18} /> Todo pago
            </div>
          )}
        </div>
      </div>

      <section className="card">
        <div className="flex flex-wrap items-end gap-3 border-b border-surface0 p-4">
          <div className="mr-auto">
            <h2 className="font-medium">Cuotas</h2>
            <p className="text-xs text-subtext0">Vencen el día 20 de cada mes (o el siguiente día hábil). No contempla feriados.</p>
          </div>
          <Field label="Seguir cuotas desde">
            <input
              type="month"
              className="input w-auto"
              value={desde ?? dash.data?.settings.cuotaDesde ?? ""}
              onChange={(e) => setDesde(e.target.value)}
            />
          </Field>
          {desde !== null && (
            <button className="btn-primary" onClick={saveDesde}>
              Guardar
            </button>
          )}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-surface0 text-left text-xs uppercase tracking-wide text-overlay1">
                <th className="px-4 py-2.5 font-medium">Período</th>
                <th className="px-4 py-2.5 font-medium">Vencimiento</th>
                <th className="px-4 py-2.5 text-right font-medium">Monto</th>
                <th className="px-4 py-2.5 font-medium">Estado</th>
                <th className="px-4 py-2.5 font-medium">Pago registrado</th>
                <th className="px-4 py-2.5" />
              </tr>
            </thead>
            <tbody>
              {c.items.map((q) => (
                <tr key={q.period} className="border-b border-surface0/60 last:border-0">
                  <td className="px-4 py-3 capitalize">{q.label}</td>
                  <td className="num px-4 py-3 text-subtext1">{fmtDate(q.vencimiento)}</td>
                  <td className="num px-4 py-3 text-right">{fmtARS(q.pago?.amount || q.monto)}</td>
                  <td className="px-4 py-3">
                    <span className={cn("chip", ESTADO_STYLE[q.estado])}>{q.estado}</span>
                  </td>
                  <td className="num px-4 py-3 text-subtext0">{q.pago ? fmtDate(q.pago.paidAt) : "—"}</td>
                  <td className="px-4 py-3 text-right">
                    {q.estado === "pagada" ? (
                      <button className="btn-ghost py-1 text-xs" onClick={() => act(() => api.unpayCuota(q.period), "Pago eliminado")}>
                        <Undo2 size={13} /> Deshacer
                      </button>
                    ) : (
                      <button className="btn-ghost py-1 text-xs" onClick={() => act(() => api.payCuota(q.period), `Cuota de ${q.label} marcada como pagada`)}>
                        <CheckCircle2 size={13} /> Ya la pagué
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="card card-pad">
        <h2 className="mb-3 font-medium">Accesos a ARCA</h2>
        <div className="grid gap-3 sm:grid-cols-2">
          <a className="btn-ghost justify-between" href="https://monotributo.afip.gob.ar/" target="_blank" rel="noreferrer">
            Portal Monotributo (pagar, VEP, credencial) <ExternalLink size={14} />
          </a>
          <a className="btn-ghost justify-between" href="https://auth.afip.gob.ar/contribuyente_/login.xhtml" target="_blank" rel="noreferrer">
            Ingresar con clave fiscal <ExternalLink size={14} />
          </a>
        </div>
      </section>
    </div>
  );
}
