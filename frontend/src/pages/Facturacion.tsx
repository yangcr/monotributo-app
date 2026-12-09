import { useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { CheckCircle2, Copy, Download, FileUp, Plus, RefreshCw, Search, XCircle } from "lucide-react";
import { api, type ImportResult, type Invoice } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { CBTE_NAMES, cbteNumber, fmtARS0, fmtDate, fmtMoney, isCredit } from "../lib/format";
import { Alert, cn, ErrorBox, Loading, Meter, Modal, PageHeader, Segmented, useToast } from "../components/ui";
import { BillingChart, ChartLegend } from "../components/BillingChart";
import { InvoiceTable, receptorLabel } from "../components/InvoiceTable";

function toBase64(f: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result).split(",", 2)[1] ?? "");
    r.onerror = () => reject(r.error);
    r.readAsDataURL(f);
  });
}

function toCSV(rows: Invoice[]) {
  const head = ["fecha", "tipo", "numero", "cliente", "moneda", "total", "cotizacion", "total_ars", "cae", "origen"];
  const esc = (v: unknown) => `"${String(v ?? "").replace(/"/g, '""')}"`;
  const lines = rows.map((i) =>
    [i.fecha, CBTE_NAMES[i.cbteTipo], cbteNumber(i.ptoVta, i.nro), receptorLabel(i), i.moneda, i.total, i.cotizacion, i.totalArs.toFixed(2), i.cae, i.source]
      .map(esc)
      .join(","),
  );
  return [head.join(","), ...lines].join("\n");
}

export default function Facturacion() {
  const [kind, setKind] = useState<"" | "C" | "E">("");
  const [q, setQ] = useState("");
  const [desde, setDesde] = useState("");
  const [hasta, setHasta] = useState("");
  const toast = useToast();

  const billing = useAsync(api.billing);
  const dash = useAsync(api.dashboard);
  const list = useAsync(() => api.invoices({ kind: kind || undefined, q: q || undefined, desde: desde || undefined, hasta: hasta || undefined }), [kind, q, desde, hasta]);

  const [syncing, setSyncing] = useState(false);
  const [importing, setImporting] = useState(false);
  const [imported, setImported] = useState<ImportResult | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const [credit, setCredit] = useState<Invoice | null>(null);
  const [crediting, setCrediting] = useState(false);
  const [creditErr, setCreditErr] = useState<string[] | null>(null);

  const totals = useMemo(() => {
    const rows = list.data ?? [];
    return rows.reduce((acc, i) => acc + (isCredit(i.cbteTipo) ? -i.totalArs : i.totalArs), 0);
  }, [list.data]);

  const reloadAll = () => {
    list.reload();
    billing.reload();
    dash.reload();
  };

  const sync = async () => {
    setSyncing(true);
    try {
      const r = await api.syncInvoices();
      toast("ok", r.imported ? `Se importaron ${r.imported} comprobantes desde ARCA` : "No hay comprobantes nuevos en ARCA");
      r.errors?.slice(0, 2).forEach((e) => toast("danger", e));
      reloadAll();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setSyncing(false);
    }
  };

  const importPDFs = async (list: FileList | null) => {
    const files = Array.from(list ?? []);
    if (!files.length) return;
    setImporting(true);
    try {
      const payload = await Promise.all(files.map(async (f) => ({ name: f.name, data: await toBase64(f) })));
      setImported(await api.importInvoices(payload));
      reloadAll();
    } catch (e) {
      toast("danger", e instanceof Error ? e.message : String(e));
    } finally {
      setImporting(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  };

  const doCredit = async () => {
    if (!credit) return;
    setCrediting(true);
    setCreditErr(null);
    try {
      const r = await api.creditNote(credit.id);
      if (r.invoice) {
        toast("ok", `Nota de crédito ${cbteNumber(r.invoice.ptoVta, r.invoice.nro)} autorizada (CAE ${r.invoice.cae})`);
        setCredit(null);
        list.reload();
        billing.reload();
      } else {
        setCreditErr(r.result.observations ?? ["ARCA rechazó la nota de crédito"]);
      }
    } catch (e) {
      setCreditErr([e instanceof Error ? e.message : String(e)]);
    } finally {
      setCrediting(false);
    }
  };

  const exportCSV = () => {
    const blob = new Blob(["﻿" + toCSV(list.data ?? [])], { type: "text/csv;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `comprobantes-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  const cat = dash.data?.category;

  return (
    <div>
      <PageHeader
        title="Facturación"
        subtitle="Tus comprobantes y tu facturación de los últimos 12 meses"
        actions={
          <>
            <input ref={fileRef} type="file" accept="application/pdf,.pdf" multiple hidden onChange={(e) => importPDFs(e.target.files)} />
            <button
              className="btn-ghost"
              onClick={() => fileRef.current?.click()}
              disabled={importing}
              title="Importá facturas emitidas fuera de la app (Comprobantes en línea, otro sistema) desde sus PDF: se lee el código QR de ARCA."
            >
              <FileUp size={15} className={cn(importing && "animate-pulse")} /> {importing ? "Importando…" : "Importar PDFs"}
            </button>
            <button className="btn-ghost" onClick={sync} disabled={syncing}>
              <RefreshCw size={15} className={cn(syncing && "animate-spin")} /> Sincronizar con ARCA
            </button>
            <Link to="/facturacion/nueva" className="btn-primary">
              <Plus size={16} /> Nueva factura
            </Link>
          </>
        }
      />

      <section className="card card-pad mb-6">
        {billing.error && <ErrorBox error={billing.error} />}
        {billing.data && (
          <>
            <div className="mb-4 flex flex-wrap items-end justify-between gap-4">
              <div>
                <div className="text-xs uppercase tracking-wider text-overlay1">
                  Período {fmtDate(billing.data.desde)} → {fmtDate(billing.data.hasta)}
                </div>
                <div className="mt-1 flex items-baseline gap-2">
                  <span className="num text-3xl font-semibold text-green">{fmtARS0(billing.data.total)}</span>
                  <span className="text-sm text-subtext0">facturados</span>
                </div>
              </div>
              {cat?.categoria && (
                <div className="min-w-[260px] flex-1 sm:max-w-sm">
                  <div className="mb-1.5 flex justify-between text-xs text-subtext0">
                    <span>
                      {cat.porcentaje.toFixed(1)}% del tope de la categoría {cat.letra}
                    </span>
                    <span className="num">{fmtARS0(cat.categoria.topeAnual)}</span>
                  </div>
                  <Meter value={cat.porcentaje} />
                </div>
              )}
            </div>
            <BillingChart months={billing.data.months} average={cat?.promedioMensual} monthlyCap={cat?.categoria ? cat.categoria.topeAnual / 12 : undefined} />
            <div className="mt-3">
              <ChartLegend hasCap={!!cat?.categoria} />
            </div>
          </>
        )}
      </section>

      <section className="card">
        <div className="flex flex-wrap items-center gap-3 border-b border-surface0 p-4">
          <h2 className="mr-auto font-medium">
            Historial de comprobantes <span className="num text-sm text-overlay1">({list.data?.length ?? 0})</span>
          </h2>
          <Segmented
            value={kind}
            onChange={setKind}
            options={[
              { value: "", label: "Todos" },
              { value: "C", label: "Factura C" },
              { value: "E", label: "Exportación" },
            ]}
          />
          <div className="relative">
            <Search size={15} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-overlay1" />
            <input className="input w-52 pl-8" placeholder="Cliente, descripción o nº" value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
          <input type="date" className="input w-auto" value={desde} onChange={(e) => setDesde(e.target.value)} title="Desde" />
          <input type="date" className="input w-auto" value={hasta} onChange={(e) => setHasta(e.target.value)} title="Hasta" />
          <button className="btn-ghost" onClick={exportCSV} disabled={!list.data?.length} title="Exportar CSV">
            <Download size={15} /> CSV
          </button>
        </div>
        {list.loading && !list.data ? (
          <Loading />
        ) : list.error ? (
          <div className="p-4">
            <ErrorBox error={list.error} onRetry={list.reload} />
          </div>
        ) : (
          <>
            <InvoiceTable invoices={list.data ?? []} onCredit={(i) => (setCreditErr(null), setCredit(i))} />
            {!!list.data?.length && (
              <div className="flex justify-end gap-2 border-t border-surface0 px-4 py-3 text-sm">
                <span className="text-subtext0">Total neto del listado (en pesos):</span>
                <span className="num font-semibold">{fmtARS0(totals)}</span>
              </div>
            )}
          </>
        )}
      </section>

      <Modal
        open={!!imported}
        onClose={() => setImported(null)}
        title="Importación de PDFs"
        wide
        footer={
          <button className="btn-primary" onClick={() => setImported(null)}>
            Listo
          </button>
        }
      >
        {imported && (
          <div className="space-y-3">
            <p className="text-sm">
              <b className="text-green">{imported.imported}</b> importadas · <b>{imported.duplicates}</b> ya estaban ·{" "}
              <b className={cn(imported.errors > 0 && "text-red")}>{imported.errors}</b> con error
            </p>
            <ul className="max-h-80 divide-y divide-surface0 overflow-y-auto rounded-lg border border-surface0 bg-mantle text-sm">
              {imported.items.map((it, i) => (
                <li key={i} className="flex items-start gap-2 px-3 py-2">
                  {it.status === "imported" ? (
                    <CheckCircle2 size={16} className="mt-0.5 shrink-0 text-green" />
                  ) : it.status === "duplicate" ? (
                    <Copy size={16} className="mt-0.5 shrink-0 text-overlay1" />
                  ) : (
                    <XCircle size={16} className="mt-0.5 shrink-0 text-red" />
                  )}
                  <div className="min-w-0">
                    <div className="truncate">{it.label || it.file}</div>
                    <div className="truncate text-xs text-overlay1">
                      {it.label && it.file}
                      {it.message && ` · ${it.message}`}
                    </div>
                  </div>
                </li>
              ))}
            </ul>
            <p className="text-xs text-subtext0">
              Del código QR se toman la fecha, el número, el importe, la moneda y el CAE. El cliente y el país se completan con la última factura al mismo
              receptor.
            </p>
          </div>
        )}
      </Modal>

      <Modal
        open={!!credit}
        onClose={() => !crediting && setCredit(null)}
        title="Anular con nota de crédito"
        footer={
          <>
            <button className="btn-ghost" onClick={() => setCredit(null)} disabled={crediting}>
              Cancelar
            </button>
            <button className="btn-danger" onClick={doCredit} disabled={crediting}>
              {crediting ? "Solicitando CAE…" : "Emitir nota de crédito"}
            </button>
          </>
        }
      >
        {credit && (
          <div className="space-y-3">
            <p>
              Se va a emitir una <b>{CBTE_NAMES[credit.cbteTipo === 11 ? 13 : 21]}</b> por el total de la factura y se va a pedir CAE a ARCA. Esta acción no se
              puede deshacer.
            </p>
            <div className="rounded-lg border border-surface0 bg-mantle p-3">
              <div className="flex justify-between">
                <span className="text-subtext0">{CBTE_NAMES[credit.cbteTipo]}</span>
                <span className="num">{cbteNumber(credit.ptoVta, credit.nro)}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-subtext0">{receptorLabel(credit)}</span>
                <span className="num font-semibold">{fmtMoney(credit.total, credit.moneda)}</span>
              </div>
            </div>
            {creditErr && (
              <Alert kind="danger" title="ARCA no autorizó la nota de crédito">
                <ul className="list-disc pl-4">
                  {creditErr.map((e, i) => (
                    <li key={i}>{e}</li>
                  ))}
                </ul>
              </Alert>
            )}
          </div>
        )}
      </Modal>
    </div>
  );
}
