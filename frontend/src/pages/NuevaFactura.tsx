import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ArrowLeft, CheckCircle2, FileText, Globe2, Save, Trash2, UserRound } from "lucide-react";
import { api, type Env, type Param, type SavedClient } from "../lib/api";
import { useAsync } from "../lib/hooks";
import { addDays, cbteNumber, fmtARS, fmtCUIT, fmtDate, fmtMoney, fmtNum, monedaName, parseAmount, todayAR } from "../lib/format";
import { Alert, cn, Field, Modal, Segmented, Spinner, useToast } from "../components/ui";
import { BudgetCalculator } from "../components/BudgetCalculator";
import { MoneyInput, toMoneyInput } from "../components/MoneyInput";

type Kind = "C" | "E";

interface Form {
  kind: Kind;
  fecha: string;
  concepto: number; // C: 1/2/3 · E: 1/2/4
  total: string;
  moneda: string;
  cotizacion: string;
  descripcion: string;
  // C
  receptorTipo: "cf" | "doc";
  docTipo: number;
  docNro: string;
  condIva: number;
  receptor: string;
  servDesde: string;
  servHasta: string;
  vtoPago: string;
  // E
  cliente: string;
  domicilio: string;
  paisDst: number;
  cuitPais: string;
  idImpositivo: string;
  idioma: number;
  fechaPago: string;
}

const today = todayAR();

const emptyForm = (): Form => ({
  kind: "C",
  fecha: today,
  concepto: 2,
  total: "",
  moneda: "PES",
  cotizacion: "",
  descripcion: "Servicios de consultoría",
  receptorTipo: "cf",
  docTipo: 80,
  docNro: "",
  condIva: 5,
  receptor: "",
  servDesde: today,
  servHasta: today,
  vtoPago: addDays(today, 10),
  cliente: "",
  domicilio: "",
  paisDst: 0,
  cuitPais: "",
  idImpositivo: "",
  idioma: 1,
  fechaPago: addDays(today, 10),
});

const norm = (s: string) =>
  s
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toUpperCase()
    .replace(/[^A-Z]/g, "");

const QUICK_COUNTRIES = ["ESTADOS UNIDOS", "ESPAÑA", "URUGUAY", "REINO UNIDO", "ALEMANIA"];

export default function NuevaFactura({ env, readOnly }: { env: Env; readOnly?: boolean }) {
  const [params] = useSearchParams();
  const nav = useNavigate();
  const toast = useToast();
  const [f, setF] = useState<Form>(emptyForm);
  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((p) => ({ ...p, [k]: v }));

  const clients = useAsync(api.clients);
  const [condIva, setCondIva] = useState<Param[]>([]);
  const [countries, setCountries] = useState<Param[]>([]);
  const [cuits, setCuits] = useState<Param[]>([]);
  const [paramErr, setParamErr] = useState<string | null>(null);
  const [selectedClient, setSelectedClient] = useState<number | null>(null);
  const [saveAs, setSaveAs] = useState("");
  const [saveOpen, setSaveOpen] = useState(false);

  const [confirm, setConfirm] = useState(false);
  const [sending, setSending] = useState(false);
  const [rejected, setRejected] = useState<string[] | null>(null);
  const [done, setDone] = useState<{ id: number; nro: string; cae: string; caeVto: string; obs: string[] } | null>(null);
  const [ctzLoading, setCtzLoading] = useState(false);

  useEffect(() => {
    api
      .condIva()
      .then(setCondIva)
      .catch((e) => setParamErr(String(e.message ?? e)));
  }, []);
  useEffect(() => {
    if (f.kind !== "E" || countries.length) return;
    Promise.all([api.countries(), api.countryCuits()])
      .then(([c, k]) => {
        setCountries([...c].sort((a, b) => a.desc.localeCompare(b.desc)));
        setCuits(k);
      })
      .catch((e) => setParamErr(String(e.message ?? e)));
  }, [f.kind, countries.length]);

  // Duplicate an existing invoice.
  useEffect(() => {
    const dup = Number(params.get("duplicar"));
    if (!dup) return;
    api
      .invoice(dup)
      .then((i) => {
        const base = emptyForm();
        setF({
          ...base,
          kind: i.kind,
          concepto: i.concepto || (i.kind === "E" ? 2 : 2),
          total: toMoneyInput(i.total),
          moneda: i.moneda,
          descripcion: i.descripcion || base.descripcion,
          receptorTipo: i.docTipo && i.docTipo !== 99 ? "doc" : "cf",
          docTipo: i.docTipo && i.docTipo !== 99 ? i.docTipo : 80,
          docNro: i.docNro ? String(i.docNro) : "",
          condIva: i.condIva || 5,
          receptor: i.kind === "C" ? i.cliente : "",
          cliente: i.kind === "E" ? i.cliente : "",
          domicilio: i.domicilio,
          paisDst: i.paisDst,
          cuitPais: i.cuitPais ? String(i.cuitPais) : "",
          idImpositivo: i.idImpositivo,
          idioma: i.idioma || 1,
        });
        toast("info", "Datos copiados de la factura " + cbteNumber(i.ptoVta, i.nro));
      })
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Exchange rate when the currency changes.
  useEffect(() => {
    if (f.moneda === "PES") {
      set("cotizacion", "");
      return;
    }
    setCtzLoading(true);
    api
      .cotizacion(f.kind, f.moneda)
      .then((r) => set("cotizacion", String(r.cotizacion)))
      .catch(() => set("cotizacion", ""))
      .finally(() => setCtzLoading(false));
  }, [f.moneda, f.kind]);

  const pickCountry = (code: number) => {
    set("paisDst", code);
    const c = countries.find((x) => Number(x.id) === code);
    if (!c) return;
    const key = norm(c.desc).slice(0, 7);
    const match = cuits.find((k) => norm(k.desc).startsWith(key) && /jur/i.test(k.desc)) ?? cuits.find((k) => norm(k.desc).startsWith(key));
    if (match) set("cuitPais", match.id);
  };

  const applyClient = (c: SavedClient) => {
    setSelectedClient(c.id);
    setF((p) => ({
      ...p,
      kind: c.kind === "EXT" ? "E" : "C",
      concepto: p.concepto === 3 && c.kind === "EXT" ? 2 : p.concepto,
      moneda: c.moneda || "PES",
      descripcion: c.descripcion || p.descripcion,
      receptorTipo: c.kind === "AR" && c.docTipo !== 99 ? "doc" : "cf",
      docTipo: c.docTipo && c.docTipo !== 99 ? c.docTipo : 80,
      docNro: c.docNro ? String(c.docNro) : "",
      condIva: c.condIva || 5,
      receptor: c.kind === "AR" ? c.name : "",
      cliente: c.kind === "EXT" ? c.name : "",
      domicilio: c.domicilio,
      paisDst: c.paisDst,
      cuitPais: c.cuitPais ? String(c.cuitPais) : "",
      idImpositivo: c.idImpositivo,
      idioma: c.idioma || 1,
    }));
  };

  // Preload the most recently used saved client (the list comes sorted by last
  // use), unless the form is a duplicate of another invoice.
  const autoApplied = useRef(false);
  useEffect(() => {
    if (autoApplied.current || !clients.data?.length || params.get("duplicar")) return;
    autoApplied.current = true;
    applyClient(clients.data[0]);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clients.data]);

  const amount = parseAmount(f.total);
  const ctz = Number(f.cotizacion) || (f.moneda === "PES" ? 1 : 0);

  const missing = useMemo(() => {
    const m: string[] = [];
    if (!(amount > 0)) m.push("el monto");
    if (!f.descripcion.trim()) m.push("la descripción");
    if (f.moneda !== "PES" && !ctz) m.push("la cotización");
    if (f.kind === "C") {
      if (f.receptorTipo === "doc" && !f.docNro.trim()) m.push("el documento del cliente");
      if (f.concepto !== 1 && (!f.servDesde || !f.servHasta || !f.vtoPago)) m.push("las fechas del servicio");
    } else {
      if (!f.cliente.trim()) m.push("el nombre del cliente");
      if (!f.domicilio.trim()) m.push("la dirección del cliente");
      if (!f.paisDst) m.push("el país de destino");
      if (!f.cuitPais && !f.idImpositivo.trim()) m.push("el CUIT país o ID impositivo");
      if (f.concepto !== 1 && !f.fechaPago) m.push("la fecha de pago");
    }
    return m;
  }, [f, amount, ctz]);

  const cfOverLimit = f.kind === "C" && f.receptorTipo === "cf" && amount * ctz >= 10_000_000;

  const body = () => ({
    kind: f.kind,
    fecha: f.fecha,
    concepto: f.concepto,
    total: amount,
    moneda: f.moneda,
    cotizacion: f.moneda === "PES" ? 1 : ctz,
    descripcion: f.descripcion.trim(),
    ...(f.kind === "C"
      ? {
          docTipo: f.receptorTipo === "cf" ? 99 : f.docTipo,
          docNro: f.receptorTipo === "cf" ? 0 : Number(f.docNro.replace(/\D/g, "")),
          condIva: f.receptorTipo === "cf" ? 5 : f.condIva,
          receptor: f.receptorTipo === "cf" ? "" : f.receptor.trim(),
          servDesde: f.servDesde,
          servHasta: f.servHasta,
          vtoPago: f.vtoPago,
        }
      : {
          cliente: f.cliente.trim(),
          domicilio: f.domicilio.trim(),
          paisDst: f.paisDst,
          cuitPais: Number(f.cuitPais) || 0,
          idImpositivo: f.idImpositivo.trim(),
          idioma: f.idioma,
          fechaPago: f.concepto === 1 ? "" : f.fechaPago,
        }),
    clientId: selectedClient ?? 0,
    saveClient: saveOpen ? saveAs.trim() : "",
  });

  const submit = async () => {
    setSending(true);
    setRejected(null);
    try {
      const r = await api.emit(body());
      if (r.invoice) {
        setConfirm(false);
        setDone({
          id: r.invoice.id,
          nro: cbteNumber(r.invoice.ptoVta, r.invoice.nro),
          cae: r.invoice.cae,
          caeVto: r.invoice.caeVto,
          obs: r.result.observations ?? [],
        });
        clients.reload();
      } else {
        setRejected(r.result.observations ?? ["ARCA rechazó el comprobante"]);
      }
    } catch (e) {
      setRejected([e instanceof Error ? e.message : String(e)]);
    } finally {
      setSending(false);
    }
  };

  const deleteClient = async (c: SavedClient) => {
    await api.deleteClient(c.id);
    if (selectedClient === c.id) setSelectedClient(null);
    clients.reload();
  };

  const countryName = countries.find((c) => Number(c.id) === f.paisDst)?.desc;
  const filteredCuits = useMemo(() => {
    if (!countryName) return cuits;
    const key = norm(countryName).slice(0, 5);
    const m = cuits.filter((k) => norm(k.desc).startsWith(key));
    return m.length ? m : cuits;
  }, [cuits, countryName]);

  return (
    <div className="pb-28">
      <Link to="/facturacion" className="mb-3 inline-flex items-center gap-1.5 text-sm text-subtext0 hover:text-text">
        <ArrowLeft size={15} /> Volver
      </Link>
      <h1 className="text-2xl font-semibold tracking-tight">Nueva factura</h1>
      <p className="mt-1 text-sm text-subtext0">Elegí un cliente guardado o completá los datos.</p>

      {readOnly && (
        <Alert kind="warn" className="mt-4" title="Modo sólo lectura">
          La app está iniciada con ARCA_READ_ONLY=true: podés armar la factura, pero ARCA no la va a autorizar.
        </Alert>
      )}
      {env !== "prod" && (
        <Alert kind={env === "mock" ? "info" : "warn"} className="mt-4">
          {env === "mock"
            ? "Modo simulación: el CAE es ficticio y no se contacta a ARCA."
            : "Homologación: ARCA autoriza el comprobante en su entorno de pruebas, sin validez fiscal."}
        </Alert>
      )}
      {paramErr && (
        <Alert kind="danger" className="mt-4" title="No se pudieron cargar los parámetros de ARCA">
          {paramErr}
        </Alert>
      )}

      {/* Saved clients */}
      {!!clients.data?.length && (
        <div className="mt-6">
          <div className="label">Clientes guardados</div>
          <div className="flex flex-wrap gap-2">
            {clients.data.map((c) => (
              <div
                key={c.id}
                className={cn(
                  "group flex items-center gap-2 rounded-lg border bg-base px-3 py-2 text-left text-sm transition",
                  selectedClient === c.id ? "border-mauve" : "border-surface0 hover:border-surface2",
                )}
              >
                <button className="text-left" onClick={() => applyClient(c)}>
                  <div className="flex items-center gap-1.5 font-medium">
                    {c.kind === "EXT" ? <Globe2 size={13} className="text-sapphire" /> : <UserRound size={13} className="text-teal" />}
                    {c.name}
                  </div>
                  <div className="text-xs text-overlay1">
                    {c.kind === "EXT" ? "Exportación" : "Factura C"} · {monedaName[c.moneda] ?? c.moneda}
                  </div>
                </button>
                <button className="ml-1 hidden text-overlay0 hover:text-red group-hover:block" title="Eliminar cliente" onClick={() => deleteClient(c)}>
                  <Trash2 size={14} />
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      <div className="lg:grid lg:grid-cols-[minmax(0,1fr)_20rem] lg:items-start lg:gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
        <div className="min-w-0">
          <section className="card card-pad mt-6 space-y-5">
            <div className="flex items-center gap-3">
              <div
                className={cn(
                  "flex size-11 items-center justify-center rounded-lg text-xl font-bold",
                  f.kind === "C" ? "bg-teal/15 text-teal" : "bg-sapphire/15 text-sapphire",
                )}
              >
                {f.kind}
              </div>
              <div>
                <h2 className="font-semibold">{f.kind === "C" ? "Factura C" : "Factura E · exportación"}</h2>
                <p className="text-sm text-subtext0">{f.kind === "C" ? "Porque sos monotributista." : "Para clientes del exterior (WSFEX)."}</p>
              </div>
            </div>

            <div className="grid gap-4 md:grid-cols-2">
              <Field label="Tu cliente es">
                <Segmented
                  value={f.kind}
                  onChange={(k) => setF((p) => ({ ...p, kind: k, concepto: 2 }))}
                  options={[
                    { value: "C", label: "De Argentina" },
                    { value: "E", label: "Del exterior" },
                  ]}
                />
              </Field>
              {f.kind === "C" ? (
                <Field label="Qué facturás">
                  <Segmented
                    value={f.concepto}
                    onChange={(v) => set("concepto", v)}
                    options={[
                      { value: 1, label: "Productos" },
                      { value: 2, label: "Servicios" },
                      { value: 3, label: "Ambos" },
                    ]}
                  />
                </Field>
              ) : (
                <Field label="Tipo de exportación">
                  <Segmented
                    value={f.concepto}
                    onChange={(v) => set("concepto", v)}
                    options={[
                      { value: 2, label: "Servicios" },
                      { value: 1, label: "Bienes" },
                      { value: 4, label: "Otros" },
                    ]}
                  />
                </Field>
              )}
            </div>

            <div className="grid gap-4 md:grid-cols-3">
              <Field
                label="Fecha del comprobante"
                hint={f.kind === "C" ? "ARCA permite hasta 5 días atrás (productos) o 10 (servicios)." : "Dentro de ±5 días de hoy."}
              >
                <input type="date" className="input" value={f.fecha} onChange={(e) => set("fecha", e.target.value)} />
              </Field>
              <Field label="Monto total">
                <div className="relative">
                  <span className="num pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-sm text-overlay1">
                    {f.moneda === "PES" ? "$" : f.moneda === "DOL" ? "US$" : "€"}
                  </span>
                  <MoneyInput className="input num pl-11 text-right text-[16px]" placeholder="0,00" value={f.total} onChange={(v) => set("total", v)} />
                </div>
              </Field>
              <Field
                label="Moneda"
                hint={
                  f.moneda !== "PES" ? (
                    <span className="flex flex-wrap items-center gap-x-1.5">
                      <span>Cotización ARCA:</span>
                      {ctzLoading ? <Spinner className="size-3" /> : <span className="num">{ctz ? fmtNum(ctz) : "—"}</span>}
                      {amount > 0 && ctz > 0 && <span className="num whitespace-nowrap">≈ {fmtARS(amount * ctz)}</span>}
                    </span>
                  ) : undefined
                }
              >
                <select className="input" value={f.moneda} onChange={(e) => set("moneda", e.target.value)}>
                  <option value="PES">Pesos (ARS)</option>
                  <option value="DOL">Dólares (USD)</option>
                  <option value="060">Euros (EUR)</option>
                </select>
              </Field>
            </div>

            <Field label={f.kind === "C" && f.concepto === 1 ? "Descripción" : "Descripción del servicio"} hint="Aparece en el PDF del comprobante.">
              <input className="input" value={f.descripcion} onChange={(e) => set("descripcion", e.target.value)} />
            </Field>

            {f.kind === "C" ? (
              <>
                <Segmented
                  value={f.receptorTipo}
                  onChange={(v) => set("receptorTipo", v)}
                  options={[
                    { value: "cf", label: "Consumidor final" },
                    { value: "doc", label: "Cliente con CUIT / DNI" },
                  ]}
                />
                {cfOverLimit && <Alert kind="warn">Desde $10.000.000 ARCA exige identificar al receptor con CUIT o DNI.</Alert>}
                {f.receptorTipo === "doc" && (
                  <div className="grid gap-4 md:grid-cols-4">
                    <Field label="Tipo de documento">
                      <select className="input" value={f.docTipo} onChange={(e) => set("docTipo", Number(e.target.value))}>
                        <option value={80}>CUIT</option>
                        <option value={86}>CUIL</option>
                        <option value={96}>DNI</option>
                      </select>
                    </Field>
                    <Field label="Número">
                      <input
                        className="input num"
                        inputMode="numeric"
                        placeholder={f.docTipo === 96 ? "30123456" : "20-12345678-3"}
                        value={f.docNro}
                        onChange={(e) => set("docNro", e.target.value)}
                      />
                    </Field>
                    <Field label="Nombre / razón social" hint="Opcional, para el PDF.">
                      <input className="input" value={f.receptor} onChange={(e) => set("receptor", e.target.value)} />
                    </Field>
                    <Field label="Condición frente al IVA">
                      <select className="input" value={f.condIva} onChange={(e) => set("condIva", Number(e.target.value))}>
                        {condIva.map((c) => (
                          <option key={c.id} value={Number(c.id)}>
                            {c.desc}
                          </option>
                        ))}
                      </select>
                    </Field>
                  </div>
                )}
                {f.concepto !== 1 && (
                  <div>
                    <div className="mb-3 border-t border-surface0 pt-4 text-sm font-medium">Fechas del servicio</div>
                    <div className="grid gap-4 md:grid-cols-3">
                      <Field label="Inicio">
                        <input type="date" className="input" value={f.servDesde} onChange={(e) => set("servDesde", e.target.value)} />
                      </Field>
                      <Field label="Fin">
                        <input type="date" className="input" value={f.servHasta} onChange={(e) => set("servHasta", e.target.value)} />
                      </Field>
                      <Field label="Vencimiento de pago">
                        <input type="date" className="input" value={f.vtoPago} onChange={(e) => set("vtoPago", e.target.value)} />
                      </Field>
                    </div>
                  </div>
                )}
              </>
            ) : (
              <div className="space-y-4 border-t border-surface0 pt-4">
                <div className="text-sm font-medium">Datos de exportación</div>
                <div className="grid gap-4 md:grid-cols-2">
                  <Field label="Nombre del cliente">
                    <input className="input" value={f.cliente} onChange={(e) => set("cliente", e.target.value)} placeholder="Acme Inc." />
                  </Field>
                  <Field label="Dirección completa del cliente">
                    <input className="input" value={f.domicilio} onChange={(e) => set("domicilio", e.target.value)} placeholder="1 Main St, New York, NY" />
                  </Field>
                </div>
                <div>
                  <div className="label">Selección rápida de país</div>
                  <div className="flex flex-wrap gap-2">
                    {QUICK_COUNTRIES.map((name) => {
                      const c = countries.find((x) => norm(x.desc).startsWith(norm(name)));
                      if (!c) return null;
                      return (
                        <button
                          key={name}
                          type="button"
                          className={cn("btn-ghost py-1.5 text-xs", f.paisDst === Number(c.id) && "!border-mauve !text-mauve")}
                          onClick={() => pickCountry(Number(c.id))}
                        >
                          {c.desc}
                        </button>
                      );
                    })}
                  </div>
                </div>
                <div className="grid gap-4 md:grid-cols-3">
                  <Field label="País de destino">
                    <select className="input" value={f.paisDst} onChange={(e) => pickCountry(Number(e.target.value))}>
                      <option value={0}>Seleccioná un país…</option>
                      {countries.map((c) => (
                        <option key={c.id} value={Number(c.id)}>
                          {c.desc}
                        </option>
                      ))}
                    </select>
                  </Field>
                  <Field label="CUIT país de destino" hint="CUIT genérico de ARCA para el país.">
                    <select className="input" value={f.cuitPais} onChange={(e) => set("cuitPais", e.target.value)}>
                      <option value="">—</option>
                      {filteredCuits.map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.desc} ({c.id})
                        </option>
                      ))}
                    </select>
                  </Field>
                  <Field label="ID impositivo del cliente" hint="Opcional si elegiste CUIT país (ej. EIN, VAT).">
                    <input className="input" value={f.idImpositivo} onChange={(e) => set("idImpositivo", e.target.value)} />
                  </Field>
                </div>
                <div className="grid gap-4 md:grid-cols-3">
                  <Field label="Idioma del comprobante">
                    <select className="input" value={f.idioma} onChange={(e) => set("idioma", Number(e.target.value))}>
                      <option value={1}>Español</option>
                      <option value={2}>Inglés</option>
                      <option value={3}>Portugués</option>
                    </select>
                  </Field>
                  {f.concepto !== 1 && (
                    <Field label="Fecha de pago" hint="Obligatoria para servicios; igual o posterior a la del comprobante.">
                      <input type="date" className="input" value={f.fechaPago} onChange={(e) => set("fechaPago", e.target.value)} />
                    </Field>
                  )}
                </div>
              </div>
            )}
          </section>

          <section className="card mt-4">
            <button className="flex w-full items-center gap-2 px-5 py-4 text-left font-medium" onClick={() => setSaveOpen((o) => !o)}>
              <Save size={16} className="text-overlay1" /> Guardar cliente <span className="text-sm font-normal text-overlay1">(opcional)</span>
              <input type="checkbox" className="ml-auto accent-mauve" checked={saveOpen} readOnly />
            </button>
            {saveOpen && (
              <div className="border-t border-surface0 px-5 py-4">
                <Field label="Nombre para identificarlo" hint="Guardamos los datos del receptor para la próxima factura.">
                  <input className="input" value={saveAs} onChange={(e) => setSaveAs(e.target.value)} placeholder={f.kind === "E" ? f.cliente : f.receptor} />
                </Field>
              </div>
            )}
          </section>
        </div>

        <aside className="mt-6 lg:sticky lg:top-4">
          <BudgetCalculator
            moneda={f.moneda}
            cotizacion={ctz}
            onUse={(n) => {
              set("total", toMoneyInput(n));
              toast("info", "Monto cargado desde la calculadora");
            }}
          />
        </aside>
      </div>

      {/* Sticky footer */}
      <div className="no-print fixed inset-x-0 bottom-0 z-30 border-t border-surface0 bg-mantle/95 backdrop-blur lg:left-60">
        <div className="mx-auto flex max-w-3xl flex-col items-center gap-2 px-4 py-3">
          {missing.length ? (
            <div className="text-sm text-peach">Falta completar: {missing.join(", ")}</div>
          ) : (
            <div className="num text-sm text-subtext0">
              Total {fmtMoney(amount, f.moneda)}
              {f.moneda !== "PES" && ctz ? ` · ≈ ${fmtARS(amount * ctz)}` : ""}
            </div>
          )}
          <button className="btn-primary w-full max-w-xl" disabled={!!missing.length || cfOverLimit} onClick={() => (setRejected(null), setConfirm(true))}>
            <FileText size={16} /> Crear factura
          </button>
        </div>
      </div>

      <Modal
        open={confirm}
        onClose={() => !sending && setConfirm(false)}
        title="Confirmar emisión"
        footer={
          <>
            <button className="btn-ghost" onClick={() => setConfirm(false)} disabled={sending}>
              Revisar
            </button>
            <button className="btn-primary" onClick={submit} disabled={sending}>
              {sending ? (
                <>
                  <Spinner className="text-crust" /> Pidiendo CAE…
                </>
              ) : (
                "Emitir y pedir CAE"
              )}
            </button>
          </>
        }
      >
        <div className="space-y-3">
          <div className="rounded-lg border border-surface0 bg-mantle p-4">
            <div className="flex items-center justify-between">
              <span className="text-subtext0">Comprobante</span>
              <span className="font-medium">{f.kind === "C" ? "Factura C" : "Factura E"}</span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-subtext0">Fecha</span>
              <span className="num">{fmtDate(f.fecha)}</span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-subtext0">Cliente</span>
              <span className="text-right">
                {f.kind === "E"
                  ? `${f.cliente} · ${countryName ?? ""}`
                  : f.receptorTipo === "cf"
                    ? "Consumidor final"
                    : `${f.receptor || ""} ${f.docTipo === 80 ? fmtCUIT(f.docNro.replace(/\D/g, "")) : f.docNro}`}
              </span>
            </div>
            <div className="mt-2 flex items-center justify-between border-t border-surface0 pt-2">
              <span className="text-subtext0">Total</span>
              <span className="num text-lg font-semibold text-green">{fmtMoney(amount, f.moneda)}</span>
            </div>
          </div>
          <p className="text-xs text-subtext0">
            {env === "prod"
              ? "Se va a emitir un comprobante REAL ante ARCA. Si hay un error, sólo se puede anular con una nota de crédito."
              : env === "homo"
                ? "Se va a emitir en el entorno de homologación de ARCA (sin validez fiscal)."
                : "Se va a simular la emisión."}
          </p>
          {rejected && (
            <Alert kind="danger" title="ARCA no autorizó el comprobante">
              <ul className="list-disc space-y-1 pl-4">
                {rejected.map((r, i) => (
                  <li key={i}>{r}</li>
                ))}
              </ul>
            </Alert>
          )}
        </div>
      </Modal>

      <Modal
        open={!!done}
        onClose={() => nav("/facturacion")}
        title="Comprobante autorizado"
        footer={
          <>
            <button className="btn-ghost" onClick={() => (setDone(null), setF(emptyForm()), setSelectedClient(null))}>
              Hacer otra
            </button>
            <button className="btn-primary" onClick={() => done && nav(`/facturacion/${done.id}`)}>
              Ver / descargar PDF
            </button>
          </>
        }
      >
        {done && (
          <div className="space-y-3 text-center">
            <CheckCircle2 size={44} className="mx-auto text-green" />
            <div className="num text-lg font-semibold">{done.nro}</div>
            <div className="rounded-lg border border-surface0 bg-mantle p-3 text-left">
              <div className="flex justify-between">
                <span className="text-subtext0">CAE</span>
                <span className="num">{done.cae}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-subtext0">Vencimiento CAE</span>
                <span className="num">{fmtDate(done.caeVto)}</span>
              </div>
            </div>
            {!!done.obs.length && (
              <Alert kind="info" title="Observaciones de ARCA">
                <ul className="list-disc pl-4 text-left">
                  {done.obs.map((o, i) => (
                    <li key={i}>{o}</li>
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
