import { useState } from "react";
import { Lock } from "lucide-react";
import { api, type Env } from "../lib/api";
import { EnvBadge } from "../components/ui";

export default function Login({ env, onLogin }: { env: Env; onLogin: () => void }) {
  const [pw, setPw] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await api.login(pw);
      onLogin();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid-bg flex min-h-full items-center justify-center p-4">
      <form onSubmit={submit} className="card w-full max-w-sm space-y-5 p-7 shadow-2xl">
        <div className="flex items-center justify-between">
          <div className="flex size-10 items-center justify-center rounded-xl bg-mauve/15 text-mauve">
            <Lock size={18} />
          </div>
          <EnvBadge env={env} />
        </div>
        <div>
          <h1 className="text-xl font-semibold">Monotributo</h1>
          <p className="text-sm text-subtext0">Ingresá la contraseña de la app.</p>
        </div>
        <input type="password" className="input" autoFocus autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} />
        {err && <div className="text-sm text-red">{err}</div>}
        <button className="btn-primary w-full" disabled={busy || !pw}>
          {busy ? "Ingresando…" : "Ingresar"}
        </button>
      </form>
    </div>
  );
}
