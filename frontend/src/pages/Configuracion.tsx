import { useEffect, useState } from "react";
import { CheckCircle2, RefreshCw, Save, ShieldCheck, XCircle } from "lucide-react";
import { api, type ArcaStatus, type PointOfSale, type Settings, type TableStatus } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { fmtCUIT, fmtDate, fmtDateTime } from "../lib/format";
import { Alert, cn, EnvBadge, ErrorBox, Field, Loading, PageHeader, Segmented, Spinner, useToast } from "../components/ui";

const LETRAS = ["", "A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K"];

function Health({ label, s }: { label: string; s: ArcaStatus["wsfe"] }) {
  const ok = !s.error && s.appServer === "OK" && s.dbServer === "OK" && s.authServer === "OK";
  return (
    <div className="flex items-start gap-3 rounded-lg border border-surface0 bg-mantle p-3 text-sm">
      {ok ? <CheckCircle2 size={17} className="mt-0.5 text-green" /> : <XCircle size={17} className="mt-0.5 text-red" />}
      <div className="min-w-0">
        <div className="font-medium">{label}</div>
        <div className="break-words text-xs text-subtext0">{s.error ? s.error : `app ${s.appServer} · db ${s.dbServer} · auth ${s.authServer}`}</div>
      </div>
    </div>
  );
}

function CategoryTable({ status, env }: { status?: TableStatus; env: string }) {
  const [t, setT] = useState<TableStatus | undefined>(status);
  const [busy, setBusy] = useState(false);
  const toast = useToast();
  useEffect(() => setT(status), [status]);
  if (!t) return null;
  const refresh = async () => {
    setBusy(true);
    try {
      const r = await api.refreshCategoryTable();
      setT(r);
      toast("ok", `Tabla vigente desde ${fmtDate(r.validFrom)}`);
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-surface0 bg-mantle p-3 text-sm">
      <div className="min-w-0 space-y-0.5">
        <div className="font-medium">
          Tabla de categorías vigente desde <span className="num">{fmtDate(t.validFrom)}</span>
        </div>
        <div className="text-xs text-subtext0">
          {t.fromArca ? (
            <>
              Leída de{" "}
              <a className="text-blue hover:underline" href={t.source} target="_blank" rel="noreferrer">
                la página de ARCA
              </a>{" "}
              el {fmtDateTime(t.fetchedAt)}.
            </>
          ) : (
            "Tabla incluida en la app."
          )}{" "}
          {env === "mock"
            ? "En simulación no se consulta ARCA."
            : t.autoUpdate
              ? "Se actualiza sola una vez por día."
              : "Actualización automática desactivada."}
        </div>
        {t.lastError && <div className="text-xs text-peach">Último intento fallido: {t.lastError}</div>}
      </div>
      {env !== "mock" && (
        <button className="btn-ghost py-1.5 text-xs" onClick={refresh} disabled={busy}>
          <RefreshCw size={13} className={cn(busy && "animate-spin")} /> Actualizar desde ARCA
        </button>
      )}
    </div>
  );
}

function PosList({ title, list, err, selected, onPick }: { title: string; list?: PointOfSale[]; err?: string; selected: number; onPick: (n: number) => void }) {
  return (
    <div>
      <div className="label">{title}</div>
      {err ? (
        <div className="text-xs text-red">{err}</div>
      ) : !list?.length ? (
        <div className="text-xs text-overlay1">ARCA no devolvió puntos de venta para web services.</div>
      ) : (
        <div className="flex flex-wrap gap-2">
          {list.map((p) => (
            <button
              key={p.nro}
              disabled={p.bloqueado || !!p.fchBaja}
              onClick={() => onPick(p.nro)}
              className={cn("btn-ghost py-1 text-xs", selected === p.nro && "!border-mauve !text-mauve")}
              title={p.tipo}
            >
              <span className="num">{String(p.nro).padStart(5, "0")}</span>
              {(p.bloqueado || p.fchBaja) && <span className="text-red">baja</span>}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export default function Configuracion() {
  const settings = useAsync(api.settings);
  const status = useAsync(api.arcaStatus);
  const [s, setS] = useState<Settings | null>(null);
  const [pos, setPos] = useState<Awaited<ReturnType<typeof api.pointsOfSale>> | null>(null);
  const [posLoading, setPosLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const toast = useToast();

  useEffect(() => {
    if (settings.data) setS(settings.data);
  }, [settings.data]);

  const loadPos = async () => {
    setPosLoading(true);
    try {
      setPos(await api.pointsOfSale());
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setPosLoading(false);
    }
  };

  const save = async () => {
    if (!s) return;
    setSaving(true);
    try {
      setS(await api.saveSettings(s));
      toast("ok", "Configuración guardada");
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  if (settings.loading || !s) return settings.error ? <ErrorBox error={settings.error} /> : <Loading />;
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS((p) => (p ? { ...p, [k]: v } : p));

  return (
    <div className="space-y-6">
      <PageHeader
        title="Configuración"
        subtitle="Conexión con ARCA, puntos de venta y datos que aparecen en tus comprobantes."
        actions={
          <button className="btn-primary" onClick={save} disabled={saving}>
            <Save size={15} /> Guardar
          </button>
        }
      />

      <section className="card card-pad space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="flex items-center gap-2 font-medium">
            <ShieldCheck size={17} className="text-green" /> Conexión con ARCA
          </h2>
          <button className="btn-ghost py-1.5 text-xs" onClick={status.reload} disabled={status.loading}>
            <RefreshCw size={13} className={cn(status.loading && "animate-spin")} /> Probar
          </button>
        </div>
        {status.error && <ErrorBox error={status.error} />}
        {status.data && (
          <>
            <div className="grid gap-3 text-sm sm:grid-cols-3">
              <div>
                <div className="label">Entorno</div>
                <div className="flex flex-wrap items-center gap-2">
                  <EnvBadge env={status.data.env} />
                  {status.data.readOnly && <span className="chip border-yellow/40 text-yellow">Sólo lectura</span>}
                </div>
              </div>
              <div>
                <div className="label">CUIT representado</div>
                <div className="num">{fmtCUIT(status.data.cuit)}</div>
              </div>
              <div>
                <div className="label">Certificado</div>
                {status.data.cert?.configured ? (
                  <div className="text-sm" title={status.data.cert.subject}>
                    <div>
                      Alias <span className="num font-medium">{status.data.cert.alias || "—"}</span>
                    </div>
                    <div className="text-xs text-overlay1">Vence {fmtDate(status.data.cert.notAfter)}</div>
                    {status.data.cert.cuit && status.data.cert.cuit !== String(status.data.cuit) && (
                      <div className="text-xs text-red">El certificado es de otra CUIT ({status.data.cert.cuit})</div>
                    )}
                  </div>
                ) : (
                  <div className="text-xs text-peach">{status.data.cert?.error ?? "No configurado"}</div>
                )}
              </div>
            </div>
            <div className="grid gap-3 md:grid-cols-2">
              <Health label="WSFEv1 · Factura C" s={status.data.wsfe} />
              <Health label="WSFEXv1 · Factura E" s={status.data.wsfex} />
            </div>
            {status.data.env === "prod" && !status.data.cert?.configured && (
              <Alert kind="warn" title="Falta el certificado de producción (data/certs/prod)">
                <ol className="list-decimal space-y-1 pl-4">
                  <li>
                    Generá la clave y el pedido: <code className="num rounded bg-surface0 px-1">server gen-csr -cuit TU_CUIT -o data/certs/prod</code>
                  </li>
                  <li>
                    En ARCA → “Administración de Certificados Digitales”: agregá un alias, subí el CSR y descargá el certificado como data/certs/prod/arca.crt.
                  </li>
                  <li>En “Administrador de Relaciones de Clave Fiscal” → Nueva relación: asociá ese certificado a los web services que vayas a usar.</li>
                </ol>
              </Alert>
            )}
            {status.data.env === "homo" && !status.data.cert?.configured && (
              <Alert kind="warn" title="Falta el certificado de homologación">
                <ol className="list-decimal space-y-1 pl-4">
                  <li>
                    Generá la clave y el pedido: <code className="num rounded bg-surface0 px-1">server gen-csr -cuit TU_CUIT</code>
                  </li>
                  <li>En ARCA, con clave fiscal, adherí “WSASS - Autogestión Certificados Homologación”.</li>
                  <li>En WSASS creá el certificado con el CSR y guardalo como data/certs/arca.crt.</li>
                  <li>Autorizá el certificado para: wsfe, wsfex, ws_sr_constancia_inscripcion y veconsumerws.</li>
                </ol>
              </Alert>
            )}
          </>
        )}
      </section>

      <section className="card card-pad space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="font-medium">Puntos de venta</h2>
          <button className="btn-ghost py-1.5 text-xs" onClick={loadPos} disabled={posLoading}>
            {posLoading ? <Spinner className="size-3" /> : <RefreshCw size={13} />} Consultar en ARCA
          </button>
        </div>
        <p className="text-xs text-subtext0">
          Tienen que ser puntos de venta de tipo “Web Services” (RECE para Factura C, FEEWS para exportación). Se dan de alta en ARCA → “Administración de
          puntos de venta y domicilios”.
        </p>
        <div className="grid gap-4 md:grid-cols-2">
          <Field label="Punto de venta · Factura C">
            <input className="input num" type="number" min={0} value={s.ptoVtaC || ""} onChange={(e) => set("ptoVtaC", Number(e.target.value))} />
          </Field>
          <Field label="Punto de venta · Factura E (exportación)">
            <input className="input num" type="number" min={0} value={s.ptoVtaE || ""} onChange={(e) => set("ptoVtaE", Number(e.target.value))} />
          </Field>
        </div>
        {pos && (
          <div className="grid gap-4 md:grid-cols-2">
            <PosList title="Habilitados para WSFEv1" list={pos.c} err={pos.errorC} selected={s.ptoVtaC} onPick={(n) => set("ptoVtaC", n)} />
            <PosList title="Habilitados para WSFEXv1" list={pos.e} err={pos.errorE} selected={s.ptoVtaE} onPick={(n) => set("ptoVtaE", n)} />
          </div>
        )}
      </section>

      <section className="card card-pad space-y-4">
        <h2 className="font-medium">Monotributo</h2>
        <div className="grid gap-4 md:grid-cols-3">
          <Field label="Actividad" hint="Define el importe del impuesto integrado.">
            <Segmented
              value={s.actividad}
              onChange={(v) => set("actividad", v)}
              options={[
                { value: "servicios", label: "Servicios" },
                { value: "bienes", label: "Venta de bienes" },
              ]}
            />
          </Field>
          <Field label="Categoría manual" hint="Vacío = se toma del padrón de ARCA.">
            <select className="input" value={s.categoriaManual} onChange={(e) => set("categoriaManual", e.target.value)}>
              {LETRAS.map((l) => (
                <option key={l} value={l}>
                  {l || "Automática (padrón)"}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Seguir cuotas desde" hint="Primer período a controlar en Deudas.">
            <input type="month" className="input" value={s.cuotaDesde} onChange={(e) => set("cuotaDesde", e.target.value)} />
          </Field>
        </div>
        <CategoryTable status={status.data?.tabla} env={status.data?.env ?? "mock"} />
      </section>

      <section className="card card-pad space-y-4">
        <h2 className="font-medium">Datos del emisor (para el PDF)</h2>
        <div className="grid gap-4 md:grid-cols-2">
          <Field label="Razón social" hint="Vacío = nombre del padrón.">
            <input className="input" value={s.razonSocial} onChange={(e) => set("razonSocial", e.target.value)} />
          </Field>
          <Field label="Domicilio comercial" hint="Vacío = domicilio fiscal del padrón.">
            <input className="input" value={s.domicilioComercial} onChange={(e) => set("domicilioComercial", e.target.value)} />
          </Field>
          <Field label="Ingresos Brutos">
            <input
              className="input"
              value={s.ingresosBrutos}
              onChange={(e) => set("ingresosBrutos", e.target.value)}
              placeholder="Exento / Nº de inscripción"
            />
          </Field>
          <Field label="Inicio de actividades">
            <input type="date" className="input" value={s.inicioActividades} onChange={(e) => set("inicioActividades", e.target.value)} />
          </Field>
        </div>
      </section>
    </div>
  );
}
