import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import QRCode from "qrcode";
import { ArrowLeft, Copy, Printer } from "lucide-react";
import { api, type InvoiceDetail } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { CBTE_LETTER, CBTE_NAMES, cbteNumber, DOC_TIPOS, fmtCUIT, fmtDate, fmtNum, isCredit, monedaName } from "../lib/format";
import { Alert, ErrorBox, Loading } from "../components/ui";

const L = {
  es: {
    original: "ORIGINAL",
    pto: "Punto de venta",
    nro: "Comp. Nro",
    fecha: "Fecha de emisión",
    cuit: "CUIT",
    iibb: "Ingresos Brutos",
    inicio: "Inicio de actividades",
    condIva: "Condición frente al IVA",
    domicilio: "Domicilio",
    periodo: "Período facturado desde",
    hasta: "hasta",
    vto: "Fecha de vto. para el pago",
    cliente: "Apellido y nombre / Razón social",
    pais: "País de destino",
    idImp: "ID impositivo",
    cuitPais: "CUIT país",
    desc: "Producto / Servicio",
    cant: "Cantidad",
    precio: "Precio unit.",
    subtotal: "Subtotal",
    total: "Importe total",
    moneda: "Moneda",
    ctz: "Tipo de cambio",
    autorizado: "Comprobante autorizado",
    cae: "CAE N°",
    caeVto: "Fecha de vto. de CAE",
    asoc: "Comprobante asociado",
    fechaPago: "Fecha de pago",
    cf: "Consumidor final",
  },
  en: {
    original: "ORIGINAL",
    pto: "Point of sale",
    nro: "Invoice No.",
    fecha: "Issue date",
    cuit: "Tax ID (CUIT)",
    iibb: "Gross income tax",
    inicio: "Start of activities",
    condIva: "VAT status",
    domicilio: "Address",
    periodo: "Billing period from",
    hasta: "to",
    vto: "Payment due date",
    cliente: "Customer",
    pais: "Destination country",
    idImp: "Tax ID",
    cuitPais: "Country CUIT",
    desc: "Product / Service",
    cant: "Qty",
    precio: "Unit price",
    subtotal: "Subtotal",
    total: "Total amount",
    moneda: "Currency",
    ctz: "Exchange rate",
    autorizado: "Authorized invoice",
    cae: "CAE No.",
    caeVto: "CAE expiration",
    asoc: "Related invoice",
    fechaPago: "Payment date",
    cf: "Final consumer",
  },
};

const CBTE_EN: Record<number, string> = { 19: "INVOICE E", 20: "DEBIT NOTE E", 21: "CREDIT NOTE E" };
const MON_EN: Record<string, string> = { PES: "Argentine pesos", DOL: "US dollars", "060": "Euros" };

function Paper({ inv }: { inv: InvoiceDetail }) {
  const [qr, setQr] = useState("");
  useEffect(() => {
    if (inv.qrUrl) QRCode.toDataURL(inv.qrUrl, { margin: 0, width: 220, errorCorrectionLevel: "M" }).then(setQr);
  }, [inv.qrUrl]);

  const en = inv.kind === "E" && inv.idioma === 2;
  const t = en ? L.en : L.es;
  const letter = CBTE_LETTER[inv.cbteTipo];
  const title = en ? CBTE_EN[inv.cbteTipo] : CBTE_NAMES[inv.cbteTipo].toUpperCase().replace(/ [CE]$/, "");
  const sym = inv.moneda === "PES" ? "$" : inv.moneda === "DOL" ? "US$" : "€";
  const e = inv.emisor;

  return (
    <div className="print-area mx-auto w-full max-w-[210mm] bg-white text-[12px] leading-snug text-neutral-900 shadow-2xl ring-1 ring-black/5">
      <div className="border-b border-neutral-300 py-1 text-center text-[11px] font-semibold tracking-[0.3em] text-neutral-600">{t.original}</div>

      {/* Header */}
      <div className="relative grid grid-cols-2 border-b border-neutral-300">
        <div className="space-y-1 border-r border-neutral-300 p-5 pr-10">
          <div className="text-xl font-bold uppercase">{e.razonSocial || "—"}</div>
          <div>
            <b>{en ? "Business name" : "Razón social"}:</b> {e.razonSocial}
          </div>
          <div>
            <b>{t.domicilio}:</b> {e.domicilio || "—"}
          </div>
          <div>
            <b>{t.condIva}:</b> {en ? "Simplified regime (Monotributo)" : e.condicionIva}
          </div>
        </div>
        <div className="absolute left-1/2 top-0 flex -translate-x-1/2 flex-col items-center border-x border-b border-neutral-400 bg-white px-3 pb-1 pt-1">
          <div className="text-4xl font-bold leading-none">{letter}</div>
          <div className="text-[9px] font-medium">COD. {String(inv.cbteTipo).padStart(3, "0")}</div>
        </div>
        <div className="space-y-1 p-5 pl-10">
          <div className="text-xl font-bold">{title}</div>
          <div className="grid grid-cols-2 gap-x-2">
            <span>
              <b>{t.pto}:</b> {String(inv.ptoVta).padStart(5, "0")}
            </span>
            <span>
              <b>{t.nro}:</b> {String(inv.nro).padStart(8, "0")}
            </span>
          </div>
          <div>
            <b>{t.fecha}:</b> {fmtDate(inv.fecha)}
          </div>
          <div>
            <b>{t.cuit}:</b> {fmtCUIT(e.cuit)}
          </div>
          <div>
            <b>{t.iibb}:</b> {e.ingresosBrutos || "—"}
          </div>
          <div>
            <b>{t.inicio}:</b> {fmtDate(e.inicioActividades)}
          </div>
        </div>
      </div>

      {/* Period */}
      {(inv.servDesde || inv.vtoPago) && (
        <div className="flex flex-wrap gap-x-8 gap-y-1 border-b border-neutral-300 px-5 py-2">
          {inv.servDesde && (
            <span>
              <b>{t.periodo}:</b> {fmtDate(inv.servDesde)} <b>{t.hasta}:</b> {fmtDate(inv.servHasta)}
            </span>
          )}
          {inv.vtoPago && (
            <span>
              <b>{inv.kind === "E" ? t.fechaPago : t.vto}:</b> {fmtDate(inv.vtoPago)}
            </span>
          )}
        </div>
      )}

      {/* Receptor */}
      <div className="grid grid-cols-2 gap-x-6 gap-y-1 border-b border-neutral-300 px-5 py-3">
        {inv.kind === "C" ? (
          <>
            <div>
              <b>{DOC_TIPOS[inv.docTipo] && inv.docTipo !== 99 ? DOC_TIPOS[inv.docTipo] : "Doc."}:</b>{" "}
              {inv.docTipo === 99 || !inv.docTipo ? "—" : inv.docTipo === 80 ? fmtCUIT(inv.docNro) : inv.docNro}
            </div>
            <div>
              <b>{t.cliente}:</b> {inv.cliente || (inv.docTipo === 99 || !inv.docTipo ? t.cf : "—")}
            </div>
            <div>
              <b>{t.condIva}:</b> {inv.docTipo === 99 || !inv.docTipo ? "Consumidor Final" : `Cód. ${inv.condIva}`}
            </div>
            <div>
              <b>{t.domicilio}:</b> {inv.domicilio || "—"}
            </div>
          </>
        ) : (
          <>
            <div>
              <b>{t.cliente}:</b> {inv.cliente}
            </div>
            <div>
              <b>{t.domicilio}:</b> {inv.domicilio}
            </div>
            <div>
              <b>{t.pais}:</b> {inv.paisDesc || inv.paisDst}
            </div>
            <div>
              {inv.idImpositivo ? (
                <>
                  <b>{t.idImp}:</b> {inv.idImpositivo}
                </>
              ) : (
                <>
                  <b>{t.cuitPais}:</b> {inv.cuitPais || "—"}
                </>
              )}
            </div>
          </>
        )}
        {inv.assoc && (
          <div className="col-span-2">
            <b>{t.asoc}:</b> {CBTE_NAMES[inv.assoc.cbteTipo]} {cbteNumber(inv.assoc.ptoVta, inv.assoc.nro)} ({fmtDate(inv.assoc.fecha)})
          </div>
        )}
      </div>

      {/* Items */}
      <div className="min-h-[90mm] px-5 py-3">
        <table className="w-full">
          <thead>
            <tr className="border-b border-neutral-400 bg-neutral-100 text-left">
              <th className="px-2 py-1.5">{t.desc}</th>
              <th className="px-2 py-1.5 text-right">{t.cant}</th>
              <th className="px-2 py-1.5 text-right">{t.precio}</th>
              <th className="px-2 py-1.5 text-right">{t.subtotal}</th>
            </tr>
          </thead>
          <tbody>
            <tr className="align-top">
              <td className="px-2 py-2">{inv.descripcion || (en ? "Services" : "Servicios")}</td>
              <td className="px-2 py-2 text-right tabular-nums">1,00</td>
              <td className="px-2 py-2 text-right tabular-nums">{fmtNum(inv.total)}</td>
              <td className="px-2 py-2 text-right tabular-nums">{fmtNum(inv.total)}</td>
            </tr>
          </tbody>
        </table>
      </div>

      {/* Totals */}
      <div className="flex justify-end border-t border-neutral-300 px-5 py-3">
        <div className="w-72 space-y-1">
          {inv.moneda !== "PES" && (
            <>
              <div className="flex justify-between">
                <span>{t.moneda}:</span>
                <span>{en ? MON_EN[inv.moneda] : monedaName[inv.moneda]}</span>
              </div>
              <div className="flex justify-between">
                <span>{t.ctz}:</span>
                <span className="tabular-nums">{fmtNum(inv.cotizacion)}</span>
              </div>
            </>
          )}
          <div className="flex justify-between">
            <span>{t.subtotal}:</span>
            <span className="tabular-nums">
              {sym} {fmtNum(inv.total)}
            </span>
          </div>
          <div className="flex justify-between border-t border-neutral-400 pt-1 text-[16px] font-bold">
            <span>{t.total}:</span>
            <span className="tabular-nums">
              {sym} {fmtNum(inv.total)}
            </span>
          </div>
        </div>
      </div>

      {/* Footer */}
      <div className="flex items-center gap-5 border-t border-neutral-300 px-5 py-4">
        {qr && <img src={qr} alt="QR ARCA" className="size-24" />}
        <div className="flex-1">
          <div className="text-lg font-bold italic">ARCA</div>
          <div className="font-semibold">{t.autorizado}</div>
          <div className="mt-1 text-[10px] text-neutral-600">
            {en
              ? "This invoice was authorized by ARCA (Argentine tax agency)."
              : "Esta Agencia no se responsabiliza por los datos ingresados en el detalle de la operación."}
          </div>
        </div>
        <div className="space-y-1 text-right">
          <div>
            <b>{t.cae}:</b> <span className="tabular-nums">{inv.cae}</span>
          </div>
          <div>
            <b>{t.caeVto}:</b> {fmtDate(inv.caeVto)}
          </div>
        </div>
      </div>
    </div>
  );
}

export default function Comprobante() {
  const { id } = useParams();
  const nav = useNavigate();
  const { data, error, loading, reload } = useAsync(() => api.invoice(Number(id)), [id]);

  useEffect(() => {
    if (!data) return;
    const prev = document.title;
    const name = CBTE_NAMES[data.cbteTipo].replace(/ /g, "-");
    document.title = `${name}-${cbteNumber(data.ptoVta, data.nro)}`;
    return () => {
      document.title = prev;
    };
  }, [data]);

  if (loading) return <Loading />;
  if (error || !data) return <ErrorBox error={error ?? "No encontrado"} onRetry={reload} />;

  return (
    <div>
      <div className="no-print mb-5 flex flex-wrap items-center gap-2">
        <Link to="/facturacion" className="mr-auto inline-flex items-center gap-1.5 text-sm text-subtext0 hover:text-text">
          <ArrowLeft size={15} /> Facturación
        </Link>
        {!isCredit(data.cbteTipo) && (
          <button className="btn-ghost" onClick={() => nav(`/facturacion/nueva?duplicar=${data.id}`)}>
            <Copy size={15} /> Duplicar
          </button>
        )}
        <button className="btn-primary" onClick={() => window.print()}>
          <Printer size={15} /> Descargar PDF
        </button>
      </div>
      <div className="no-print mb-4 space-y-2">
        {data.hasCredit && <Alert kind="warn">Esta factura fue anulada con una nota de crédito.</Alert>}
        {data.source === "arca" && (
          <Alert kind="info">Comprobante importado de ARCA: la descripción y algunos datos del receptor pueden no estar disponibles.</Alert>
        )}
        {data.source === "pdf" && (
          <Alert kind="info">
            Comprobante importado desde su PDF (código QR de ARCA): fecha, número, importe y CAE son los del QR; cliente, país y descripción se
            completaron con otra factura al mismo receptor.
          </Alert>
        )}
        {data.observaciones && <Alert kind="info" title="Observaciones de ARCA">{data.observaciones}</Alert>}
      </div>
      <Paper inv={data} />
      <p className="no-print mt-3 text-center text-xs text-overlay1">Usá "Descargar PDF" y elegí "Guardar como PDF" en el diálogo de impresión.</p>
    </div>
  );
}
