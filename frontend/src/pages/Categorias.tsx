import { useEffect, useState } from "react";
import { ExternalLink, RefreshCw } from "lucide-react";
import { api, type Category, type CategoryStatus } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { fmtARS, fmtARS0, fmtDate, fmtDateTime } from "../lib/format";
import { Alert, cn, ErrorBox, Loading, PageHeader, Segmented, useToast } from "../components/ui";

type Actividad = "servicios" | "bienes";

/** The monotributo category table in use (read from ARCA), with the user's position in it. */
export default function Categorias() {
  const data = useAsync(api.categoryTable);
  const [mine, setMine] = useState<CategoryStatus | null>(null);
  const [actividad, setActividad] = useState<Actividad>("servicios");
  const [env, setEnv] = useState("mock");
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  useEffect(() => {
    api
      .settings()
      .then((s) => setActividad(s.actividad === "bienes" ? "bienes" : "servicios"))
      .catch(() => {});
    api
      .session()
      .then((s) => setEnv(s.env))
      .catch(() => {});
    // Category, 12-month billing and suggestion (slower: padrón + billing).
    api
      .dashboard()
      .then((d) => setMine(d.category))
      .catch(() => {});
  }, []);

  const refresh = async () => {
    setBusy(true);
    try {
      const r = await api.refreshCategoryTable();
      data.reload();
      toast("ok", `Tabla vigente desde ${fmtDate(r.validFrom)}`);
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  if (data.error) return <ErrorBox error={data.error} />;
  if (data.loading || !data.data) return <Loading />;
  const { table, status } = data.data;
  const cuota = (c: Category) => (actividad === "servicios" ? c.totalServicios : c.totalBienes);
  const impuesto = (c: Category) => (actividad === "servicios" ? c.impuestoServicios : c.impuestoBienes);
  const facturado = mine?.facturado12m ?? null;

  return (
    <div className="space-y-6">
      <PageHeader
        title="Categorías"
        subtitle={
          <>
            Tabla del monotributo de ARCA vigente desde <span className="num">{fmtDate(table.validFrom)}</span>.
          </>
        }
        actions={
          <>
            <a className="btn-ghost" href={table.source} target="_blank" rel="noreferrer">
              <ExternalLink size={15} /> Ver en ARCA
            </a>
            {env !== "mock" && (
              <button className="btn-ghost" onClick={refresh} disabled={busy}>
                <RefreshCw size={15} className={cn(busy && "animate-spin")} /> Actualizar desde ARCA
              </button>
            )}
          </>
        }
      />

      {mine && (
        <section className="grid gap-4 sm:grid-cols-3">
          <div className="card card-pad">
            <div className="label">Tu categoría</div>
            <div className="text-3xl font-semibold text-mauve">{mine.letra || "—"}</div>
            <div className="text-xs text-overlay1">
              {mine.fuente === "padron" ? "Según el padrón de ARCA" : mine.fuente === "manual" ? "Cargada a mano en Configuración" : "Sin datos"}
            </div>
          </div>
          <div className="card card-pad">
            <div className="label">Facturado en 12 meses</div>
            <div className="num text-2xl font-semibold">{fmtARS0(mine.facturado12m)}</div>
            <div className="text-xs text-overlay1">
              Del {fmtDate(mine.desde)} al {fmtDate(mine.hasta)}
            </div>
          </div>
          <div className="card card-pad">
            <div className="label">Te correspondería</div>
            <div className={cn("text-3xl font-semibold", mine.excluido ? "text-red" : mine.sugerida !== mine.letra ? "text-peach" : "text-green")}>
              {mine.excluido ? "Excluido" : mine.sugerida || "—"}
            </div>
            <div className="text-xs text-overlay1">Próxima recategorización: {fmtDate(mine.recategorizacion)}</div>
          </div>
        </section>
      )}
      {mine?.excluido && (
        <Alert kind="danger" title="Superás el tope de la categoría K">
          Con lo facturado en los últimos 12 meses quedarías excluido del monotributo. Consultalo con un contador.
        </Alert>
      )}

      <section className="card overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface0 px-5 py-3">
          <h2 className="font-medium">Topes y cuota mensual</h2>
          <Segmented
            value={actividad}
            onChange={setActividad}
            options={[
              { value: "servicios", label: "Servicios" },
              { value: "bienes", label: "Venta de bienes" },
            ]}
          />
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[46rem] text-sm">
            <thead>
              <tr className="border-b border-surface0 text-left text-xs uppercase tracking-wider text-overlay1">
                <th className="px-5 py-2.5 font-medium">Categoría</th>
                <th className="px-3 py-2.5 text-right font-medium">Ingresos brutos anuales</th>
                <th className="px-3 py-2.5 text-right font-medium">Por mes (promedio)</th>
                <th className="px-3 py-2.5 text-right font-medium">Impuesto integrado</th>
                <th className="px-3 py-2.5 text-right font-medium">SIPA</th>
                <th className="px-3 py-2.5 text-right font-medium">Obra social</th>
                <th className="px-5 py-2.5 text-right font-medium">Cuota mensual</th>
              </tr>
            </thead>
            <tbody>
              {table.categories.map((c, i) => {
                const isMine = mine?.letra === c.letra;
                const isSug = !mine?.excluido && mine?.sugerida === c.letra && !isMine;
                const prev = i > 0 ? table.categories[i - 1].topeAnual : 0;
                // Where the 12-month billing falls.
                const here = facturado !== null && facturado > prev && facturado <= c.topeAnual;
                return (
                  <tr
                    key={c.letra}
                    className={cn("border-b border-surface0 last:border-0", isMine ? "bg-mauve/10" : isSug ? "bg-peach/10" : "hover:bg-surface0/40")}
                  >
                    <td className="px-5 py-2.5">
                      <div className="flex items-center gap-2">
                        <span className={cn("text-[15px] font-semibold", isMine ? "text-mauve" : isSug ? "text-peach" : "text-surface2 in-data-[theme=latte]:text-overlay0")}>{c.letra}</span>
                        {isMine && <span className="chip bg-mauve/15 text-mauve">tu categoría</span>}
                        {isSug && <span className="chip bg-peach/15 text-peach">según lo facturado</span>}
                      </div>
                    </td>
                    <td className="num px-3 py-2.5 text-right">
                      {fmtARS0(c.topeAnual)}
                      {here && facturado !== null && (
                        <div className="mt-1 ml-auto h-1 w-28 overflow-hidden rounded bg-surface0" title={`Facturado: ${fmtARS0(facturado)}`}>
                          <div className="h-full bg-mauve" style={{ width: `${Math.min(100, ((facturado - prev) / (c.topeAnual - prev)) * 100)}%` }} />
                        </div>
                      )}
                    </td>
                    <td className="num px-3 py-2.5 text-right text-subtext0">{fmtARS0(c.topeAnual / 12)}</td>
                    <td className="num px-3 py-2.5 text-right text-subtext0">{fmtARS(impuesto(c))}</td>
                    <td className="num px-3 py-2.5 text-right text-subtext0">{fmtARS(c.sipa)}</td>
                    <td className="num px-3 py-2.5 text-right text-subtext0">{fmtARS(c.obraSocial)}</td>
                    <td className={cn("num px-5 py-2.5 text-right font-semibold", isMine && "text-mauve")}>{fmtARS(cuota(c))}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <div className="space-y-1 border-t border-surface0 bg-mantle px-5 py-3 text-xs text-overlay1">
          <p>
            {status.fromArca ? (
              <>Leída de la página de ARCA el {fmtDateTime(status.fetchedAt)}.</>
            ) : (
              <>Tabla incluida en la app (todavía no se leyó de ARCA).</>
            )}{" "}
            {env === "mock"
              ? "En simulación no se consulta ARCA."
              : status.autoUpdate
                ? "Se actualiza sola una vez por día."
                : "Actualización automática desactivada."}
          </p>
          {status.lastError && <p className="text-peach">Último intento fallido: {status.lastError}</p>}
          <p>ARCA también fija límites de superficie afectada, energía eléctrica, alquileres y precio unitario máximo: están en la página de ARCA.</p>
        </div>
      </section>
    </div>
  );
}
