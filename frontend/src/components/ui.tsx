import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { AlertTriangle, CheckCircle2, Info, Loader2, X, XCircle } from "lucide-react";
import type { Env } from "../lib/api";

export function cn(...c: (string | false | null | undefined)[]) {
  return c.filter(Boolean).join(" ");
}

export function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-subtext0">{subtitle}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function Spinner({ className = "" }: { className?: string }) {
  return <Loader2 className={cn("animate-spin text-overlay1", className)} size={18} />;
}

export function Loading({ label = "Cargando…" }: { label?: string }) {
  return (
    <div className="flex items-center gap-2 py-16 text-sm text-subtext0 justify-center">
      <Spinner /> {label}
    </div>
  );
}

export function Alert({
  kind = "info",
  title,
  children,
  className,
}: {
  kind?: "info" | "warn" | "danger" | "ok";
  title?: ReactNode;
  children?: ReactNode;
  className?: string;
}) {
  const styles = {
    info: ["border-blue/30 bg-blue/5", "text-blue", Info],
    warn: ["border-yellow/30 bg-yellow/5", "text-yellow", AlertTriangle],
    danger: ["border-red/30 bg-red/5", "text-red", XCircle],
    ok: ["border-green/30 bg-green/5", "text-green", CheckCircle2],
  } as const;
  const [box, color, Icon] = styles[kind];
  return (
    <div className={cn("flex gap-3 rounded-xl border p-4 text-sm", box, className)}>
      <Icon size={18} className={cn("mt-0.5 shrink-0", color)} />
      <div className="min-w-0 flex-1">
        {title && <div className="font-medium text-text">{title}</div>}
        {children && <div className={cn("text-subtext1", title ? "mt-1" : "")}>{children}</div>}
      </div>
    </div>
  );
}

export function ErrorBox({ error, onRetry }: { error: string; onRetry?: () => void }) {
  return (
    <Alert kind="danger" title="No se pudo cargar">
      <div className="break-words">{error}</div>
      {onRetry && (
        <button className="btn-ghost mt-3" onClick={onRetry}>
          Reintentar
        </button>
      )}
    </Alert>
  );
}

const ENV_STYLE: Record<Env, [string, string]> = {
  mock: ["bg-peach/15 text-peach border-peach/30", "Simulación"],
  homo: ["bg-yellow/15 text-yellow border-yellow/30", "Homologación"],
  prod: ["bg-red/15 text-red border-red/40", "Producción"],
};

export function EnvBadge({ env, className }: { env: Env; className?: string }) {
  const [style, label] = ENV_STYLE[env];
  return (
    <span className={cn("chip border", style, className)} title={`Entorno ARCA: ${env}`}>
      <span className="size-1.5 rounded-full bg-current" />
      {label}
    </span>
  );
}

/** Horizontal meter. Color shifts green → yellow → red with the value. */
export function Meter({ value, className }: { value: number; className?: string }) {
  const v = Math.max(0, Math.min(100, value));
  const color = value >= 100 ? "bg-red" : value >= 80 ? "bg-peach" : value >= 60 ? "bg-yellow" : "bg-green";
  return (
    <div className={cn("h-2 w-full overflow-hidden rounded-full bg-surface0", className)}>
      <div className={cn("h-full rounded-full transition-all duration-700", color)} style={{ width: `${v}%` }} />
    </div>
  );
}

export function Modal({
  open,
  onClose,
  title,
  children,
  footer,
  wide,
}: {
  open: boolean;
  onClose: () => void;
  title: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}) {
  useEffect(() => {
    if (!open) return;
    const h = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-crust/70 p-4 backdrop-blur-sm" onMouseDown={onClose}>
      <div
        className={cn("card flex max-h-[90vh] w-full flex-col shadow-2xl", wide ? "max-w-2xl" : "max-w-md")}
        onMouseDown={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
      >
        <div className="flex items-center justify-between border-b border-surface0 px-5 py-4">
          <h2 className="font-semibold">{title}</h2>
          <button className="text-overlay1 hover:text-text" onClick={onClose} aria-label="Cerrar">
            <X size={18} />
          </button>
        </div>
        <div className="overflow-y-auto px-5 py-4 text-sm">{children}</div>
        {footer && <div className="flex justify-end gap-2 border-t border-surface0 px-5 py-3">{footer}</div>}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- toasts

type Toast = { id: number; kind: "ok" | "danger" | "info"; text: string };
const ToastCtx = createContext<(kind: Toast["kind"], text: string) => void>(() => {});

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const push = useCallback((kind: Toast["kind"], text: string) => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t, { id, kind, text }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 5000);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="no-print fixed bottom-4 right-4 z-[60] flex w-80 flex-col gap-2">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={cn(
              "card flex items-start gap-2 px-4 py-3 text-sm shadow-xl",
              t.kind === "ok" && "border-green/40",
              t.kind === "danger" && "border-red/40",
            )}
          >
            {t.kind === "ok" ? (
              <CheckCircle2 size={16} className="mt-0.5 shrink-0 text-green" />
            ) : t.kind === "danger" ? (
              <XCircle size={16} className="mt-0.5 shrink-0 text-red" />
            ) : (
              <Info size={16} className="mt-0.5 shrink-0 text-blue" />
            )}
            <span>{t.text}</span>
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export const useToast = () => useContext(ToastCtx);

export function Field({ label, children, hint, className }: { label: ReactNode; children: ReactNode; hint?: ReactNode; className?: string }) {
  return (
    <label className={cn("block", className)}>
      <span className="label">{label}</span>
      {children}
      {hint && <span className="mt-1 block text-xs text-overlay1">{hint}</span>}
    </label>
  );
}

export function Segmented<T extends string | number>({
  value,
  onChange,
  options,
  className,
}: {
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: ReactNode }[];
  className?: string;
}) {
  return (
    <div className={cn("seg", className)} role="radiogroup">
      {options.map((o) => (
        <button
          type="button"
          key={String(o.value)}
          data-active={o.value === value}
          role="radio"
          aria-checked={o.value === value}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

/** Renders children only when printing, replacing the whole app. */
export function PrintPortal({ children }: { children: ReactNode }) {
  useEffect(() => {
    document.documentElement.classList.add("print-portal");
    return () => document.documentElement.classList.remove("print-portal");
  }, []);
  return createPortal(<div className="print-only">{children}</div>, document.body);
}
