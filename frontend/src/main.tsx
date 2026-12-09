import { StrictMode, useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Route, Routes } from "react-router-dom";
import "./index.css";
import { api, setUnauthorizedHandler, type Env } from "./lib/api";
import { Layout } from "./components/Layout";
import { Loading, ToastProvider } from "./components/ui";
import Dashboard from "./pages/Dashboard";
import Facturacion from "./pages/Facturacion";
import NuevaFactura from "./pages/NuevaFactura";
import Comprobante from "./pages/Comprobante";
import Deudas from "./pages/Deudas";
import Categorias from "./pages/Categorias";
import Constancias from "./pages/Constancias";
import Buzon from "./pages/Buzon";
import Configuracion from "./pages/Configuracion";
import Login from "./pages/Login";

function NotFound() {
  return <div className="py-20 text-center text-subtext0">Página no encontrada.</div>;
}

function App() {
  const [state, setState] = useState<{ ready: boolean; auth: boolean; authEnabled: boolean; env: Env; readOnly: boolean }>({
    ready: false,
    auth: false,
    authEnabled: false,
    env: "mock",
    readOnly: false,
  });

  const check = useCallback(() => {
    api
      .session()
      .then((s) => setState({ ready: true, auth: s.authenticated, authEnabled: s.authEnabled, env: s.env, readOnly: !!s.readOnly }))
      .catch(() => setState((p) => ({ ...p, ready: true })));
  }, []);

  useEffect(() => {
    check();
    setUnauthorizedHandler(() => setState((p) => ({ ...p, auth: false })));
  }, [check]);

  if (!state.ready) return <Loading />;
  if (!state.auth) return <Login env={state.env} onLogin={check} />;

  const logout = async () => {
    await api.logout().catch(() => {});
    setState((p) => ({ ...p, auth: false }));
  };

  return (
    <Routes>
      <Route element={<Layout env={state.env} readOnly={state.readOnly} authEnabled={state.authEnabled} onLogout={logout} />}>
        <Route index element={<Dashboard />} />
        <Route path="facturacion" element={<Facturacion />} />
        <Route path="facturacion/nueva" element={<NuevaFactura env={state.env} readOnly={state.readOnly} />} />
        <Route path="facturacion/:id" element={<Comprobante />} />
        <Route path="deudas" element={<Deudas />} />
        <Route path="categorias" element={<Categorias />} />
        <Route path="constancias" element={<Constancias />} />
        <Route path="buzon" element={<Buzon />} />
        <Route path="configuracion" element={<Configuracion />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BrowserRouter>
      <ToastProvider>
        <App />
      </ToastProvider>
    </BrowserRouter>
  </StrictMode>,
);
