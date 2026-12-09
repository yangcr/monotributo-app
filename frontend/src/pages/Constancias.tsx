import { useState } from "react";
import { CreditCard, ExternalLink, FileBadge, HeartPulse, ListChecks, Printer, RefreshCw } from "lucide-react";
import { api, type Persona } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { fmtCUIT, fmtDateTime } from "../lib/format";
import { cn, ErrorBox, Loading, Modal, PageHeader, PrintPortal, useToast } from "../components/ui";

const periodo = (p: string) => (p && p.length >= 6 ? `${p.slice(4, 6)}/${p.slice(0, 4)}` : p || "—");

function Constancia({ p }: { p: Persona }) {
  return (
    <div className="print-area bg-white p-8 text-[12px] leading-relaxed text-neutral-900">
      <div className="mb-4 border-b border-neutral-300 pb-3">
        <div className="text-lg font-bold">Datos de inscripción en el padrón de ARCA</div>
        <div className="text-[11px] text-neutral-600">
          Consulta al web service ws_sr_constancia_inscripcion · {fmtDateTime(p.fetchedAt)}. Este resumen no reemplaza la constancia oficial.
        </div>
      </div>
      <table className="w-full">
        <tbody className="[&_td]:py-1 [&_td:first-child]:w-56 [&_td:first-child]:font-semibold">
          <tr>
            <td>CUIT</td>
            <td>{fmtCUIT(p.cuit)}</td>
          </tr>
          <tr>
            <td>Apellido y nombre / Razón social</td>
            <td>{p.nombre}</td>
          </tr>
          <tr>
            <td>Tipo de persona</td>
            <td>{p.tipoPersona}</td>
          </tr>
          <tr>
            <td>Estado de la clave</td>
            <td>{p.estadoClave}</td>
          </tr>
          <tr>
            <td>Domicilio fiscal</td>
            <td>
              {[p.domicilio, p.localidad, p.provincia, p.codPostal && `CP ${p.codPostal}`].filter(Boolean).join(", ")}
            </td>
          </tr>
          {p.monotributo && (
            <>
              <tr>
                <td>Categoría de monotributo</td>
                <td>
                  {p.monotributo.descCategoria} (desde {periodo(p.monotributo.periodo)})
                </td>
              </tr>
              <tr>
                <td>Actividad de monotributo</td>
                <td>
                  {p.monotributo.actividadDesc} {p.monotributo.actividadId ? `(${p.monotributo.actividadId})` : ""}
                </td>
              </tr>
            </>
          )}
        </tbody>
      </table>
      {!!p.impuestos?.length && (
        <>
          <div className="mb-1 mt-4 font-semibold">Impuestos</div>
          <table className="w-full border border-neutral-300">
            <tbody>
              {p.impuestos.map((i) => (
                <tr key={i.id} className="border-b border-neutral-200">
                  <td className="px-2 py-1">{i.desc}</td>
                  <td className="px-2 py-1">{i.estado}</td>
                  <td className="px-2 py-1">desde {periodo(i.periodo)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
      {!!p.actividades?.length && (
        <>
          <div className="mb-1 mt-4 font-semibold">Actividades</div>
          <table className="w-full border border-neutral-300">
            <tbody>
              {p.actividades.map((a) => (
                <tr key={`${a.id}-${a.orden}`} className="border-b border-neutral-200">
                  <td className="px-2 py-1">{a.id}</td>
                  <td className="px-2 py-1">{a.desc}</td>
                  <td className="px-2 py-1">{a.orden === 1 ? "Principal" : "Secundaria"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}

const OTROS = [
  {
    icon: CreditCard,
    color: "text-yellow bg-yellow/15",
    title: "Para pagar el monotributo",
    doc: "Credencial de pago (F.152)",
    href: "https://monotributo.afip.gob.ar/",
  },
  {
    icon: HeartPulse,
    color: "text-pink bg-pink/15",
    title: "Para la prepaga o la obra social",
    doc: "Formulario 184",
    href: "https://monotributo.afip.gob.ar/",
  },
  {
    icon: ListChecks,
    color: "text-lavender bg-lavender/15",
    title: "Para ver los trámites que hiciste en ARCA",
    doc: "Mis trámites",
    href: "https://auth.afip.gob.ar/contribuyente_/login.xhtml",
  },
];

export default function Constancias() {
  const { data, error, loading, reload, setData } = useAsync(() => api.profile(false));
  const [show, setShow] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const toast = useToast();

  const refresh = async () => {
    setRefreshing(true);
    try {
      setData(await api.profile(true));
      toast("ok", "Datos del padrón actualizados");
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Constancias" subtitle="Tus datos de inscripción en ARCA y accesos a los documentos oficiales." />

      {loading && !data ? (
        <Loading />
      ) : error && !data ? (
        <ErrorBox error={error} onRetry={reload} />
      ) : (
        data && (
          <section className="card card-pad">
            <div className="flex flex-wrap items-center gap-4">
              <div className="flex size-12 items-center justify-center rounded-xl bg-blue/15 text-blue">
                <FileBadge size={22} />
              </div>
              <div className="mr-auto">
                <div className="text-xs text-subtext0">Para un cliente, un banco o un alquiler</div>
                <div className="text-lg font-semibold">Constancia de inscripción</div>
                <div className="mt-1 flex flex-wrap gap-2">
                  <span className={cn("chip", data.estadoClave === "ACTIVO" ? "bg-green/15 text-green" : "bg-red/15 text-red")}>{data.estadoClave || "—"}</span>
                  {data.monotributo && <span className="chip bg-mauve/15 text-mauve">Monotributo cat. {data.monotributo.categoria}</span>}
                  <span className="text-xs text-overlay1">Actualizado {fmtDateTime(data.fetchedAt)}</span>
                </div>
              </div>
              <button className="btn-ghost" onClick={refresh} disabled={refreshing}>
                <RefreshCw size={15} className={cn(refreshing && "animate-spin")} /> Actualizar
              </button>
              <button className="btn-primary" onClick={() => setShow(true)}>
                <Printer size={15} /> Ver / imprimir
              </button>
            </div>
            {!!data.errores?.length && (
              <div className="mt-3 rounded-lg border border-yellow/30 bg-yellow/5 p-3 text-sm text-subtext1">
                ARCA informó: {data.errores.join(" · ")}
              </div>
            )}
            <div className="mt-5 grid gap-4 border-t border-surface0 pt-5 text-sm sm:grid-cols-2 lg:grid-cols-4">
              <div>
                <div className="label">CUIT</div>
                <div className="num">{fmtCUIT(data.cuit)}</div>
              </div>
              <div>
                <div className="label">Domicilio fiscal</div>
                <div>{[data.domicilio, data.localidad].filter(Boolean).join(", ") || "—"}</div>
              </div>
              <div>
                <div className="label">Categoría</div>
                <div>{data.monotributo?.descCategoria ?? "—"}</div>
              </div>
              <div>
                <div className="label">Actividad</div>
                <div className="line-clamp-2">{data.monotributo?.actividadDesc ?? data.actividades?.[0]?.desc ?? "—"}</div>
              </div>
            </div>
          </section>
        )
      )}

      <div>
        <h2 className="mb-3 text-sm font-medium text-subtext0">Otros documentos</h2>
        <p className="mb-3 text-xs text-overlay1">
          ARCA no expone estos documentos por web service: se descargan desde sus portales con clave fiscal.
        </p>
        <div className="grid gap-4 md:grid-cols-3">
          {OTROS.map((o) => (
            <div key={o.doc} className="card card-pad flex flex-col">
              <div className="mb-4 flex items-center gap-3">
                <div className={cn("flex size-9 items-center justify-center rounded-lg", o.color)}>
                  <o.icon size={17} />
                </div>
                <div className="text-sm font-medium">{o.title}</div>
              </div>
              <div className="mt-auto flex items-center justify-between border-t border-surface0 pt-3">
                <span className="text-sm">{o.doc}</span>
                <a className="btn-ghost py-1.5 text-xs" href={o.href} target="_blank" rel="noreferrer">
                  Abrir en ARCA <ExternalLink size={13} />
                </a>
              </div>
            </div>
          ))}
        </div>
      </div>

      <Modal
        open={show}
        onClose={() => setShow(false)}
        title="Datos de inscripción"
        wide
        footer={
          <button className="btn-primary" onClick={() => window.print()}>
            <Printer size={15} /> Imprimir / PDF
          </button>
        }
      >
        {data && (
          <div className="overflow-hidden rounded-lg">
            <Constancia p={data} />
          </div>
        )}
      </Modal>
      {show && data && (
        <PrintPortal>
          <Constancia p={data} />
        </PrintPortal>
      )}
    </div>
  );
}
