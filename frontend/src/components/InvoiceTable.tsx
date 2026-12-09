import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Copy, FileDown, MoreVertical, Undo2 } from "lucide-react";
import type { Invoice } from "../lib/api";
import { CBTE_NAMES, cbteNumber, DOC_TIPOS, fmtDate, fmtMoney, fmtARS, isCredit } from "../lib/format";
import { cn } from "./ui";

export function receptorLabel(i: Invoice) {
  if (i.cliente) return i.cliente;
  if (i.docTipo === 99 || i.docTipo === 0) return "Consumidor final";
  return `${DOC_TIPOS[i.docTipo] ?? "Doc"} ${i.docNro}`;
}

function RowMenu({ inv, onCredit }: { inv: Invoice; onCredit?: (i: Invoice) => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const nav = useNavigate();
  useEffect(() => {
    if (!open) return;
    const h = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", h);
    return () => document.removeEventListener("mousedown", h);
  }, [open]);
  const canCredit = !isCredit(inv.cbteTipo) && onCredit;
  return (
    <div className="relative" ref={ref}>
      <button className="rounded-md p-1.5 text-overlay1 hover:bg-surface0 hover:text-text" onClick={() => setOpen((o) => !o)} aria-label="Acciones">
        <MoreVertical size={16} />
      </button>
      {open && (
        <div className="card absolute right-0 z-20 mt-1 w-56 py-1 text-sm shadow-xl">
          {!isCredit(inv.cbteTipo) && (
            <button className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-surface0" onClick={() => nav(`/facturacion/nueva?duplicar=${inv.id}`)}>
              <Copy size={15} className="text-overlay1" /> Duplicar
            </button>
          )}
          {canCredit && (
            <button
              className="flex w-full items-center gap-2 px-3 py-2 text-left text-red hover:bg-surface0"
              onClick={() => {
                setOpen(false);
                onCredit(inv);
              }}
            >
              <Undo2 size={15} /> Anular (nota de crédito)
            </button>
          )}
          <Link className="flex w-full items-center gap-2 px-3 py-2 hover:bg-surface0" to={`/facturacion/${inv.id}`}>
            <FileDown size={15} className="text-overlay1" /> Ver / descargar PDF
          </Link>
        </div>
      )}
    </div>
  );
}

export function InvoiceTable({ invoices, onCredit, compact }: { invoices: Invoice[]; onCredit?: (i: Invoice) => void; compact?: boolean }) {
  if (!invoices.length) {
    return <div className="py-12 text-center text-sm text-subtext0">Todavía no hay comprobantes.</div>;
  }
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b border-surface0 text-left text-xs uppercase tracking-wide text-overlay1">
            <th className="px-4 py-2.5 font-medium">Fecha</th>
            <th className="px-4 py-2.5 font-medium">Comprobante</th>
            <th className="px-4 py-2.5 font-medium">Cliente</th>
            {!compact && <th className="px-4 py-2.5 font-medium">Origen</th>}
            <th className="px-4 py-2.5 text-right font-medium">Monto</th>
            {!compact && <th className="px-4 py-2.5 text-right font-medium">En pesos</th>}
            <th className="w-20 px-2 py-2.5" />
          </tr>
        </thead>
        <tbody>
          {invoices.map((i) => {
            const credit = isCredit(i.cbteTipo);
            return (
              <tr key={i.id} className="border-b border-surface0/60 last:border-0 hover:bg-surface0/30">
                <td className="num whitespace-nowrap px-4 py-3 text-subtext1">{fmtDate(i.fecha)}</td>
                <td className="whitespace-nowrap px-4 py-3">
                  <Link to={`/facturacion/${i.id}`} className="hover:text-mauve">
                    <div className="font-medium">{CBTE_NAMES[i.cbteTipo]}</div>
                    <div className="num text-xs text-overlay1">{cbteNumber(i.ptoVta, i.nro)}</div>
                  </Link>
                </td>
                <td className="max-w-[220px] truncate px-4 py-3 text-subtext1" title={receptorLabel(i)}>
                  {receptorLabel(i)}
                </td>
                {!compact && (
                  <td className="px-4 py-3">
                    <span className={cn("chip", i.source === "app" ? "bg-green/10 text-green" : "bg-surface0 text-subtext0")}>
                      {i.source === "app" ? "App" : i.source === "pdf" ? "PDF" : "ARCA"}
                    </span>
                  </td>
                )}
                <td className={cn("num whitespace-nowrap px-4 py-3 text-right font-medium", credit && "text-red")}>
                  {credit ? "−" : ""}
                  {fmtMoney(i.total, i.moneda)}
                </td>
                {!compact && (
                  <td className={cn("num whitespace-nowrap px-4 py-3 text-right text-subtext0", credit && "text-red/80")}>
                    {i.moneda === "PES" ? "" : (credit ? "−" : "") + fmtARS(i.totalArs)}
                  </td>
                )}
                <td className="px-2 py-3">
                  <div className="flex items-center justify-end gap-1">
                    <Link to={`/facturacion/${i.id}`} className="rounded-md p-1.5 text-overlay1 hover:bg-surface0 hover:text-text" title="PDF">
                      <FileDown size={16} />
                    </Link>
                    <RowMenu inv={i} onCredit={onCredit} />
                  </div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
