import { useMemo, useState } from "react";
import { Mail, MailOpen, Paperclip, RefreshCw } from "lucide-react";
import { api, type MailMessage } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { fmtDate, fmtDateTime, timeAgo } from "../lib/format";
import { Alert, cn, ErrorBox, Loading, Modal, PageHeader, Segmented, Spinner, useToast } from "../components/ui";

const MES = ["ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sept", "oct", "nov", "dic"];

export default function Buzon() {
  const [filtro, setFiltro] = useState<0 | 1 | 2>(0);
  const [sistema, setSistema] = useState("");
  const { data, error, loading, reload } = useAsync(() => api.mailbox(filtro), [filtro]);
  const toast = useToast();
  const [syncing, setSyncing] = useState(false);
  const [confirm, setConfirm] = useState<MailMessage | null>(null);
  const [open, setOpen] = useState<MailMessage | null>(null);
  const [reading, setReading] = useState(false);

  const sistemas = useMemo(() => [...new Set((data?.items ?? []).map((m) => m.sistemaDesc).filter(Boolean))].sort(), [data]);
  const items = (data?.items ?? []).filter((m) => !sistema || m.sistemaDesc === sistema);

  const sync = async () => {
    setSyncing(true);
    try {
      const r = await api.syncMailbox();
      toast("ok", `Buzón actualizado (${r.fetched} comunicaciones de los últimos 360 días)`);
      reload();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setSyncing(false);
    }
  };

  const read = async (m: MailMessage) => {
    setConfirm(null);
    setReading(true);
    setOpen(m);
    try {
      const full = await api.readMail(m.id);
      setOpen(full);
      reload();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
      setOpen(null);
    } finally {
      setReading(false);
    }
  };

  // Unread messages ask for confirmation: reading them in ARCA counts as being notified.
  const onClick = (m: MailMessage) => (m.estado === 1 ? setConfirm(m) : read(m));

  return (
    <div className="space-y-5">
      <PageHeader
        title="Buzón"
        subtitle="Lo que ARCA manda a tu Domicilio Fiscal Electrónico (Ventanilla Electrónica)."
        actions={
          <button className="btn-ghost" onClick={sync} disabled={syncing}>
            <RefreshCw size={15} className={cn(syncing && "animate-spin")} /> Buscar novedades
          </button>
        }
      />

      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          value={filtro}
          onChange={setFiltro}
          options={[
            { value: 0, label: "Todas" },
            { value: 1, label: "Sin leer" },
            { value: 2, label: "Leídas" },
          ]}
        />
        {sistemas.length > 1 && (
          <select className="input w-auto" value={sistema} onChange={(e) => setSistema(e.target.value)}>
            <option value="">Todos los organismos</option>
            {sistemas.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
        )}
        <span className="ml-auto text-xs text-overlay1">Última búsqueda {timeAgo(data?.lastSync)}</span>
      </div>

      {loading && !data ? (
        <Loading />
      ) : error ? (
        <ErrorBox error={error} onRetry={reload} />
      ) : (
        <section className="card overflow-hidden">
          {!items.length && (
            <div className="py-14 text-center text-sm text-subtext0">
              No hay comunicaciones{filtro === 1 ? " sin leer" : ""}. Tocá “Buscar novedades” para consultar ARCA.
            </div>
          )}
          <ul>
            {items.map((m) => {
              const d = new Date(m.fechaPublicacion);
              const unread = m.estado === 1;
              return (
                <li key={m.id} className="border-b border-surface0/60 last:border-0">
                  <button className="flex w-full items-center gap-4 px-4 py-3 text-left hover:bg-surface0/30" onClick={() => onClick(m)}>
                    <div className="w-10 shrink-0 text-center">
                      <div className="num text-lg font-semibold leading-none">{d.getDate()}</div>
                      <div className="text-[11px] text-overlay1">{MES[d.getMonth()]}</div>
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-xs text-overlay1">{m.sistemaDesc}</div>
                      <div className={cn("truncate", unread ? "font-semibold text-text" : "text-subtext1")}>{m.asunto}</div>
                    </div>
                    {m.tieneAdjunto && <Paperclip size={15} className="shrink-0 text-overlay1" />}
                    {unread ? (
                      <span className="chip shrink-0 bg-peach/15 text-peach">
                        <Mail size={11} /> Nueva
                      </span>
                    ) : (
                      <MailOpen size={15} className="shrink-0 text-overlay0" />
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      )}

      <Modal
        open={!!confirm}
        onClose={() => setConfirm(null)}
        title="Abrir comunicación"
        footer={
          <>
            <button className="btn-ghost" onClick={() => setConfirm(null)}>
              Cancelar
            </button>
            <button className="btn-primary" onClick={() => confirm && read(confirm)}>
              Abrir y marcar como leída
            </button>
          </>
        }
      >
        <Alert kind="warn" title="Esto registra la lectura en ARCA">
          Al abrir la comunicación, ARCA la marca como leída en tu Domicilio Fiscal Electrónico. La lectura tiene efectos de notificación (corren los plazos).
        </Alert>
        {confirm && <p className="mt-3 font-medium">{confirm.asunto}</p>}
      </Modal>

      <Modal open={!!open} onClose={() => setOpen(null)} title={open?.asunto ?? ""} wide>
        {open && (
          <div className="space-y-3">
            <div className="flex flex-wrap gap-x-6 gap-y-1 text-xs text-subtext0">
              <span>{open.sistemaDesc}</span>
              <span>Publicada {fmtDateTime(open.fechaPublicacion)}</span>
              {open.fechaVencimiento && <span>Vence {fmtDate(open.fechaVencimiento)}</span>}
              <span>ID {open.id}</span>
            </div>
            {reading ? (
              <div className="flex items-center gap-2 py-6 text-subtext0">
                <Spinner /> Leyendo desde ARCA…
              </div>
            ) : (
              <div className="whitespace-pre-wrap rounded-lg border border-surface0 bg-mantle p-4 leading-relaxed">{open.mensaje}</div>
            )}
            {(open.tieneAdjunto || !!open.adjuntos?.length) && (
              <Alert kind="info">Esta comunicación tiene adjuntos: descargalos desde la Ventanilla Electrónica de ARCA.</Alert>
            )}
          </div>
        )}
      </Modal>
    </div>
  );
}
