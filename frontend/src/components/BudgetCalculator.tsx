import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowDown, ArrowLeftToLine, ArrowUp, Calculator, Plus, RotateCcw, Settings2, Trash2, X } from "lucide-react";
import { api, type CalcRow } from "../lib/api";
import { fmtARS, fmtMoney, parseAmount } from "../lib/format";
import { cn, Spinner } from "./ui";
import { MoneyInput, toMoneyInput } from "./MoneyInput";

type Extra = { id: number; label: string; value: string };

const toInput = toMoneyInput;
const isMono = (r: CalcRow) => r.kind === "monotributo";
const newID = () => "r" + Math.random().toString(36).slice(2, 9);

function AmountInput({ value, onChange, onBlur, placeholder }: { value: string; onChange: (v: string) => void; onBlur?: () => void; placeholder?: string }) {
  const bad = value.trim() !== "" && Number.isNaN(parseAmount(value));
  return (
    <div className="relative">
      <span className="num pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-xs text-overlay1">$</span>
      <MoneyInput
        className={cn("input num py-1.5 pl-6 text-right text-sm", bad && "!border-red")}
        placeholder={placeholder ?? "0"}
        value={value}
        onChange={onChange}
        onBlur={onBlur}
      />
    </div>
  );
}

/** Edits the calculator's expense items: name, initial amount, remembered or not, order. */
function RowsEditor({ rows, onCancel, onSave }: { rows: CalcRow[]; onCancel: () => void; onSave: (rows: CalcRow[]) => Promise<void> }) {
  const [draft, setDraft] = useState(() => rows.map((r) => ({ ...r, defText: toInput(r.default) })));
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const upd = (i: number, patch: Partial<(typeof draft)[number]>) => setDraft((p) => p.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const move = (i: number, d: number) =>
    setDraft((p) => {
      const n = [...p];
      [n[i], n[i + d]] = [n[i + d], n[i]];
      return n;
    });
  const hasMono = draft.some(isMono);

  const save = async () => {
    setBusy(true);
    setErr("");
    try {
      await onSave(
        draft.map(({ defText, ...r }) => {
          const d = parseAmount(defText);
          return { ...r, label: r.label.trim(), default: !isMono(r) && Number.isFinite(d) ? d : undefined };
        }),
      );
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };

  return (
    <div className="space-y-3 px-4 py-3">
      <p className="text-xs text-subtext0">
        <b>Monto inicial</b>: con qué arranca el rubro si no hay nada recordado. <b>Recordar</b>: guarda el último monto que escribas (desactivalo para gastos
        que cambian todos los meses, como las tarjetas).
      </p>
      {draft.map((r, i) => (
        <div key={r.id} className="space-y-1.5 rounded-lg border border-surface0 bg-mantle p-2">
          <div className="flex items-center gap-1">
            <input className="input py-1.5 text-sm" value={r.label} placeholder="Nombre del rubro" onChange={(e) => upd(i, { label: e.target.value })} />
            <button className="p-1 text-overlay1 hover:text-text disabled:opacity-30" disabled={i === 0} onClick={() => move(i, -1)} title="Subir">
              <ArrowUp size={14} />
            </button>
            <button
              className="p-1 text-overlay1 hover:text-text disabled:opacity-30"
              disabled={i === draft.length - 1}
              onClick={() => move(i, 1)}
              title="Bajar"
            >
              <ArrowDown size={14} />
            </button>
            <button className="p-1 text-overlay1 hover:text-red" onClick={() => setDraft((p) => p.filter((_, j) => j !== i))} title="Quitar rubro">
              <Trash2 size={14} />
            </button>
          </div>
          {isMono(r) ? (
            <p className="text-xs text-overlay1">Se completa con la cuota de tu categoría.</p>
          ) : (
            <div className="grid grid-cols-[minmax(0,1fr)_8.5rem] items-center gap-2">
              <label className="flex items-center gap-1.5 text-xs text-subtext1">
                <input type="checkbox" className="accent-mauve" checked={r.persist} onChange={(e) => upd(i, { persist: e.target.checked })} />
                Recordar
              </label>
              <AmountInput value={r.defText} placeholder="inicial" onChange={(v) => upd(i, { defText: v })} />
            </div>
          )}
        </div>
      ))}
      <div className="flex flex-wrap gap-2">
        <button
          className="btn-ghost flex-1 justify-center py-1.5 text-xs"
          onClick={() => setDraft((p) => [...p, { id: newID(), label: "", persist: true, defText: "" }])}
        >
          <Plus size={13} /> Agregar rubro
        </button>
        {!hasMono && (
          <button
            className="btn-ghost flex-1 justify-center py-1.5 text-xs"
            onClick={() => setDraft((p) => [...p, { id: "monotributo", label: "Monotributo", persist: true, kind: "monotributo", defText: "" }])}
          >
            <Plus size={13} /> Cuota de monotributo
          </button>
        )}
      </div>
      {err && <p className="text-xs text-red">{err}</p>}
      <div className="flex gap-2">
        <button className="btn-ghost flex-1 justify-center" onClick={onCancel} disabled={busy}>
          Cancelar
        </button>
        <button className="btn-primary flex-1 justify-center" onClick={save} disabled={busy || draft.some((r) => !r.label.trim())}>
          {busy ? <Spinner className="text-crust" /> : "Guardar rubros"}
        </button>
      </div>
    </div>
  );
}

/**
 * "¿Cuánto facturar?": adds up the month's expenses. The items are configured
 * by each user (RowsEditor). Remembered amounts are saved in the app's local
 * database (not in ARCA); the monotributo item follows the category's cuota;
 * the month's extra rows are not saved.
 */
export function BudgetCalculator({ moneda, cotizacion, onUse }: { moneda: string; cotizacion: number; onUse: (total: number) => void }) {
  const [rows, setRows] = useState<CalcRow[] | null>(null);
  const [vals, setVals] = useState<Record<string, string>>({});
  const [extras, setExtras] = useState<Extra[]>([]);
  const [editing, setEditing] = useState(false);
  const [cuota, setCuota] = useState<number | null>(null);
  const [disponible, setDisponible] = useState<number | null>(null);
  const [categoria, setCategoria] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveErr, setSaveErr] = useState(false);
  const nextId = useRef(1);
  const savedRef = useRef<Record<string, number>>({});
  const cuotaRef = useRef<number | null>(null);
  const rowsRef = useRef<CalcRow[]>([]);
  // Amounts edited but not saved yet (null = remove the saved value).
  const pending = useRef<Record<string, number | null>>({});
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const flush = (keepalive = false) => {
    if (timer.current) clearTimeout(timer.current);
    timer.current = null;
    const values = pending.current;
    if (!Object.keys(values).length) return;
    pending.current = {};
    setSaving(true);
    api
      .patchCalculator(values, keepalive)
      .then(() => setSaveErr(false))
      .catch(() => {
        // Keep them to retry with the next edit, unless newer edits replaced them.
        pending.current = { ...values, ...pending.current };
        setSaveErr(true);
      })
      .finally(() => setSaving(false));
  };

  /** Initial amount of a row: remembered value, else the cuota or its default. */
  const initial = (r: CalcRow, saved: Record<string, number>) =>
    toInput((r.persist ? saved[r.id] : undefined) ?? (isMono(r) ? (cuotaRef.current ?? undefined) : r.default));

  const apply = (rs: CalcRow[], saved: Record<string, number>, keepTyped: boolean) => {
    rowsRef.current = rs;
    savedRef.current = saved;
    setRows(rs);
    setVals((prev) => Object.fromEntries(rs.map((r) => [r.id, keepTyped && prev[r.id] !== undefined ? prev[r.id] : initial(r, saved)])));
  };

  // Rows and remembered amounts: shown as soon as they arrive.
  useEffect(() => {
    api
      .calculator()
      .then((c) => apply(c.rows, c.values, false))
      .catch(() => apply([], {}, false));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Monotributo cuota and room left under the category cap (slower: padrón + billing).
  useEffect(() => {
    api
      .dashboard()
      .then((d) => {
        const cat = d.category;
        cuotaRef.current = cat?.cuota ?? null;
        setCuota(cat?.cuota ?? null);
        setDisponible(cat && !cat.excluido ? cat.disponible : null);
        setCategoria(cat?.letra ?? "");
        const mono = rowsRef.current.find(isMono);
        if (cat?.cuota && mono && savedRef.current[mono.id] === undefined) {
          setVals((p) => (!p[mono.id] ? { ...p, [mono.id]: toInput(cat.cuota) } : p));
        }
      })
      .catch(() => {});
  }, []);

  // Save what is pending when leaving the page (SPA navigation, reload, close).
  useEffect(() => {
    const onHide = () => flush(true);
    window.addEventListener("pagehide", onHide);
    return () => {
      window.removeEventListener("pagehide", onHide);
      flush(true);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const edit = (row: CalcRow, text: string) => {
    setVals((p) => ({ ...p, [row.id]: text }));
    if (!row.persist) return;
    const n = parseAmount(text);
    if (text.trim() !== "" && !Number.isFinite(n)) return; // invalid: do not save
    let v: number | null = Number.isFinite(n) ? n : row.default !== undefined ? 0 : null;
    // The cuota follows the category unless it was changed by hand.
    if (isMono(row) && cuotaRef.current !== null && v !== null && Math.abs(v - cuotaRef.current) < 0.005) v = null;
    pending.current[row.id] = v;
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => flush(), 400);
  };

  const saveRows = async (next: CalcRow[]) => {
    flush();
    const r = await api.saveCalculatorRows(next);
    apply(r.rows, r.values, true);
    setEditing(false);
  };

  const total = useMemo(() => {
    const sum = (s: string | undefined) => (s && Number.isFinite(parseAmount(s)) ? parseAmount(s) : 0);
    return (rows ?? []).reduce((a, r) => a + sum(vals[r.id]), 0) + extras.reduce((a, e) => a + sum(e.value), 0);
  }, [rows, vals, extras]);

  if (!rows)
    return (
      <div className="card card-pad flex items-center justify-center py-10">
        <Spinner />
      </div>
    );

  const foreign = moneda !== "PES";
  const inMoneda = foreign && cotizacion > 0 ? total / cotizacion : total;
  const overCap = disponible !== null && total > disponible;
  const remembered = rows.filter((r) => r.persist && !isMono(r)).map((r) => r.label.toLowerCase());
  const notRemembered = rows.filter((r) => !r.persist).map((r) => r.label.toLowerCase());

  return (
    <div className="card overflow-hidden">
      <div className="flex items-center gap-2 border-b border-surface0 px-4 py-3">
        <Calculator size={16} className="text-mauve" />
        <h2 className="font-medium">¿Cuánto facturar?</h2>
        <span className="ml-auto flex items-center gap-2">
          {saving ? <span className="text-xs text-overlay0">guardando…</span> : saveErr && <span className="text-xs text-red">sin guardar</span>}
          {!editing && (
            <button className="text-overlay1 hover:text-text" title="Editar rubros" onClick={() => (flush(), setEditing(true))}>
              <Settings2 size={15} />
            </button>
          )}
        </span>
      </div>

      {editing ? (
        <RowsEditor rows={rows} onCancel={() => setEditing(false)} onSave={saveRows} />
      ) : (
        <>
          <div className="space-y-2 px-4 py-3">
            {!rows.length && (
              <button className="btn-ghost w-full justify-center py-2 text-xs" onClick={() => setEditing(true)}>
                <Settings2 size={13} /> Configurá tus rubros de gastos
              </button>
            )}
            {rows.map((r) => {
              const v = vals[r.id] ?? "";
              const cuotaEdited = isMono(r) && cuota !== null && v !== "" && Math.abs(parseAmount(v) - cuota) >= 0.005;
              return (
                <div key={r.id} className="grid grid-cols-[minmax(0,1fr)_8.5rem] items-center gap-2">
                  <label className="truncate text-sm text-subtext1" title={r.label}>
                    {r.label}
                    {isMono(r) && categoria && <span className="ml-1 text-xs text-overlay1">(cat. {categoria})</span>}
                  </label>
                  <div className="flex items-center gap-1">
                    <AmountInput value={v} onChange={(t) => edit(r, t)} onBlur={() => flush()} />
                    {cuotaEdited && (
                      <button
                        className="text-overlay1 hover:text-text"
                        title={`Volver a la cuota de la categoría (${fmtARS(cuota!)})`}
                        onClick={() => {
                          edit(r, toInput(cuota!));
                          flush();
                        }}
                      >
                        <RotateCcw size={13} />
                      </button>
                    )}
                  </div>
                </div>
              );
            })}

            {extras.length > 0 && <div className="label pt-2">Este mes</div>}
            {extras.map((e) => (
              <div key={e.id} className="grid grid-cols-[minmax(0,1fr)_8.5rem] items-center gap-2">
                <input
                  className="input py-1.5 text-sm"
                  placeholder="Concepto"
                  value={e.label}
                  onChange={(ev) => setExtras((p) => p.map((x) => (x.id === e.id ? { ...x, label: ev.target.value } : x)))}
                />
                <div className="flex items-center gap-1">
                  <AmountInput value={e.value} onChange={(v) => setExtras((p) => p.map((x) => (x.id === e.id ? { ...x, value: v } : x)))} />
                  <button className="text-overlay1 hover:text-red" title="Quitar" onClick={() => setExtras((p) => p.filter((x) => x.id !== e.id))}>
                    <X size={14} />
                  </button>
                </div>
              </div>
            ))}
            <button
              className="btn-ghost mt-1 w-full justify-center py-1.5 text-xs"
              onClick={() => setExtras((p) => [...p, { id: nextId.current++, label: "", value: "" }])}
              title="Gastos de un mes especial: no se guardan."
            >
              <Plus size={13} /> Agregar gasto del mes
            </button>
          </div>

          <div className="space-y-2 border-t border-surface0 bg-mantle px-4 py-3">
            <div className="flex items-baseline justify-between">
              <span className="text-sm text-subtext0">Necesitás facturar</span>
              <span className="num text-lg font-semibold text-green">{fmtARS(total)}</span>
            </div>
            {foreign && (
              <div className="flex items-baseline justify-between text-xs text-subtext0">
                <span>En {moneda === "DOL" ? "dólares" : "la moneda elegida"}</span>
                <span className="num">{cotizacion > 0 ? fmtMoney(inMoneda, moneda) : "sin cotización"}</span>
              </div>
            )}
            {disponible !== null && (
              <div className={cn("flex items-baseline justify-between text-xs", overCap ? "text-peach" : "text-subtext0")}>
                <span>Margen hasta el tope{categoria && ` de la ${categoria}`}</span>
                <span className="num">{fmtARS(disponible)}</span>
              </div>
            )}
            {overCap && <p className="text-xs text-peach">Facturar esto te pasa del tope de tu categoría en los últimos 12 meses.</p>}
            <button
              className="btn-primary w-full justify-center"
              disabled={!(total > 0) || (foreign && !(cotizacion > 0))}
              onClick={() => onUse(Math.round(inMoneda * 100) / 100)}
            >
              <ArrowLeftToLine size={15} /> Usar como monto
            </button>
            <p className="text-[11px] leading-snug text-overlay1">
              {remembered.length > 0 && <>Se recuerdan {remembered.join(", ")} (en la app, no en ARCA). </>}
              {notRemembered.length > 0 && <>No se guardan {notRemembered.join(", ")} ni los gastos del mes.</>}
              {notRemembered.length === 0 && <>Los gastos del mes no se guardan.</>}
            </p>
          </div>
        </>
      )}
    </div>
  );
}
