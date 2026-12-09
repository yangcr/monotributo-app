import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import { FileText, Inbox, Layers, LayoutDashboard, LogOut, Menu, Moon, Plus, Settings, Stamp, Sun, Wallet, X } from "lucide-react";
import { api, type Env } from "../lib/api";
import { cn, EnvBadge } from "./ui";

const NAV = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
  { to: "/facturacion", label: "Facturación", icon: FileText, end: true },
  { to: "/deudas", label: "Deudas", icon: Wallet },
  { to: "/categorias", label: "Categorías", icon: Layers },
  { to: "/constancias", label: "Constancias", icon: Stamp },
  { to: "/buzon", label: "Buzón", icon: Inbox },
];

function Logo() {
  return (
    <div className="flex items-center gap-2.5 px-2">
      <svg viewBox="0 0 32 32" className="size-8">
        <rect width="32" height="32" rx="8" className="fill-surface0" />
        <path d="M7 22l6-7 5 4 7-9" fill="none" className="stroke-green" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round" />
        <circle cx="25" cy="10" r="2.2" className="fill-yellow" />
      </svg>
      <div className="leading-tight">
        <div className="text-[15px] font-semibold tracking-tight">Monotributo</div>
        <div className="text-[11px] text-overlay1">gestión ARCA</div>
      </div>
    </div>
  );
}

function NavItem({ to, label, icon: Icon, end, badge }: { to: string; label: string; icon: typeof FileText; end?: boolean; badge?: number }) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        cn(
          "group flex items-center gap-3 rounded-lg px-3 py-2 text-sm transition",
          isActive ? "bg-surface0 text-text" : "text-subtext0 hover:bg-surface0/50 hover:text-text",
        )
      }
    >
      {({ isActive }) => (
        <>
          <Icon size={17} className={cn(isActive ? "text-mauve" : "text-overlay1 group-hover:text-subtext1")} />
          <span className="flex-1">{label}</span>
          {!!badge && <span className="num rounded-md bg-peach/20 px-1.5 text-[11px] font-semibold text-peach">{badge}</span>}
        </>
      )}
    </NavLink>
  );
}

export function useTheme() {
  const [theme, setTheme] = useState(() => document.documentElement.dataset.theme || "mocha");
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("theme", theme);
    } catch {
      /* ignore */
    }
  }, [theme]);
  return [theme, () => setTheme((t) => (t === "mocha" ? "latte" : "mocha"))] as const;
}

export function Layout({ env, readOnly, authEnabled, onLogout }: { env: Env; readOnly: boolean; authEnabled: boolean; onLogout: () => void }) {
  const [theme, toggleTheme] = useTheme();
  const [open, setOpen] = useState(false);
  const [unread, setUnread] = useState(0);
  const loc = useLocation();

  useEffect(() => setOpen(false), [loc.pathname]);
  useEffect(() => {
    api
      .mailbox(1)
      .then((r) => setUnread(r.items.length))
      .catch(() => {});
  }, [loc.pathname]);

  const sidebar = (
    <div className="flex h-full flex-col gap-6 px-3 py-5">
      <div className="flex items-center justify-between">
        <Logo />
        <button className="text-overlay1 lg:hidden" onClick={() => setOpen(false)} aria-label="Cerrar menú">
          <X size={18} />
        </button>
      </div>

      <div>
        <div className="mb-1.5 px-3 text-[11px] font-semibold uppercase tracking-wider text-overlay0">Gestión</div>
        <nav className="flex flex-col gap-0.5">
          {NAV.map((n) => (
            <NavItem key={n.to} {...n} badge={n.to === "/buzon" ? unread : undefined} />
          ))}
        </nav>
      </div>

      <div>
        <div className="mb-1.5 px-3 text-[11px] font-semibold uppercase tracking-wider text-overlay0">Acciones rápidas</div>
        <nav className="flex flex-col gap-0.5">
          <NavItem to="/facturacion/nueva" label="Nueva factura" icon={Plus} />
          <NavItem to="/configuracion" label="Configuración" icon={Settings} />
        </nav>
      </div>

      <div className="mt-auto space-y-3">
        <div className="rounded-lg border border-surface0 bg-mantle p-3 text-xs text-subtext0">
          <div className="mb-1.5 flex items-center justify-between">
            <span>Entorno ARCA</span>
            <EnvBadge env={env} />
          </div>
          {env === "mock" && <p>Datos simulados. No se contacta a ARCA.</p>}
          {env === "homo" && <p>Homologación: comprobantes de prueba, sin validez fiscal.</p>}
          {env === "prod" && <p className="text-red">Producción: los comprobantes son reales.</p>}
        </div>
        <div className="flex gap-2">
          <button className="btn-ghost flex-1" onClick={toggleTheme} title="Cambiar tema">
            {theme === "mocha" ? <Sun size={15} /> : <Moon size={15} />}
            {theme === "mocha" ? "Latte" : "Mocha"}
          </button>
          {authEnabled && (
            <button className="btn-ghost" onClick={onLogout} title="Cerrar sesión">
              <LogOut size={15} />
            </button>
          )}
        </div>
      </div>
    </div>
  );

  return (
    <div className="flex h-full">
      <aside className="no-print hidden w-60 shrink-0 border-r border-surface0 bg-mantle lg:block">{sidebar}</aside>

      {open && (
        <div className="no-print fixed inset-0 z-40 bg-crust/70 lg:hidden" onClick={() => setOpen(false)}>
          <aside className="h-full w-64 border-r border-surface0 bg-mantle" onClick={(e) => e.stopPropagation()}>
            {sidebar}
          </aside>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="no-print flex items-center justify-between border-b border-surface0 bg-mantle px-4 py-3 lg:hidden">
          <button onClick={() => setOpen(true)} aria-label="Abrir menú">
            <Menu size={20} />
          </button>
          <Logo />
          <EnvBadge env={env} />
        </header>
        {env === "prod" &&
          (readOnly ? (
            <div className="no-print border-b border-yellow/40 bg-yellow/10 px-4 py-1.5 text-center text-xs font-medium text-yellow">
              PRODUCCIÓN · SÓLO LECTURA: se consultan datos reales, pero no se emiten comprobantes ni se abren comunicaciones del Buzón
            </div>
          ) : (
            <div className="no-print border-b border-red/40 bg-red/10 px-4 py-1.5 text-center text-xs font-medium text-red">
              PRODUCCIÓN · los comprobantes emitidos tienen validez fiscal
            </div>
          ))}
        <main className="min-w-0 flex-1 overflow-y-auto">
          <div className="mx-auto max-w-7xl px-4 py-6 lg:px-8 lg:py-8">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  );
}
