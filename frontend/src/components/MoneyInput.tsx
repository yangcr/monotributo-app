import { useLayoutEffect, useRef, type InputHTMLAttributes } from "react";

/**
 * Formats what the user types as an Argentine amount: digits only, thousands
 * separated with dots, comma for decimals (max 2). "1250000" → "1.250.000",
 * "320500,5" → "320.500,5".
 */
export function formatTyped(raw: string): string {
  const s = raw.replace(/[^\d,]/g, "");
  const i = s.indexOf(",");
  let int = i >= 0 ? s.slice(0, i) : s;
  const dec = i >= 0 ? s.slice(i + 1).replace(/,/g, "").slice(0, 2) : null;
  int = int.replace(/^0+(?=\d)/, "");
  const intFmt = int.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  return dec === null ? intFmt : `${intFmt || "0"},${dec}`;
}

/** Formats a number for a MoneyInput ("1.250.000,5"). */
export function toMoneyInput(n: number | null | undefined): string {
  if (!n || !Number.isFinite(n)) return "";
  // Not toLocaleString: Spanish locales leave 4-digit numbers ungrouped.
  const fixed = Math.abs(n).toFixed(2).replace(/\.?0+$/, "").replace(".", ",");
  return formatTyped(fixed);
}

// Characters that carry meaning (dots are decoration and are recomputed).
const significant = (c: string) => (c >= "0" && c <= "9") || c === ",";

type Props = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange" | "type"> & {
  value: string;
  onChange: (formatted: string) => void;
};

/** Amount input that formats thousands while typing and keeps the caret in place. */
export function MoneyInput({ value, onChange, onKeyDown, ...rest }: Props) {
  const ref = useRef<HTMLInputElement>(null);
  // Number of significant characters left of the caret after the last edit.
  const caret = useRef<number | null>(null);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || caret.current === null || document.activeElement !== el) return;
    let n = caret.current;
    let pos = 0;
    while (pos < value.length && n > 0) {
      if (significant(value[pos])) n--;
      pos++;
    }
    el.setSelectionRange(pos, pos);
    caret.current = null;
  }, [value]);

  const emit = (raw: string, caretPos: number) => {
    caret.current = [...raw.slice(0, caretPos)].filter(significant).length;
    onChange(formatTyped(raw));
  };

  return (
    <input
      {...rest}
      ref={ref}
      type="text"
      inputMode="decimal"
      autoComplete="off"
      value={value}
      onChange={(e) => emit(e.target.value, e.target.selectionStart ?? e.target.value.length)}
      onKeyDown={(e) => {
        // The dot (also the numpad's) means decimals: write a comma instead.
        if ((e.key === "." || e.key === "Decimal") && !e.ctrlKey && !e.metaKey) {
          e.preventDefault();
          const el = e.currentTarget;
          if (value.includes(",")) return;
          const start = el.selectionStart ?? value.length;
          const end = el.selectionEnd ?? start;
          emit(value.slice(0, start) + "," + value.slice(end), start + 1);
        }
        // Backspace right after a thousands dot deletes the digit before it.
        if (e.key === "Backspace") {
          const el = e.currentTarget;
          const start = el.selectionStart ?? 0;
          if (start === el.selectionEnd && start > 0 && value[start - 1] === ".") {
            e.preventDefault();
            emit(value.slice(0, start - 2) + value.slice(start), start - 2);
          }
        }
        onKeyDown?.(e);
      }}
    />
  );
}
