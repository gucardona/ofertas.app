import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { Navigate, Outlet, useNavigate } from "react-router";
import { api, isUnauthenticated } from "../api/client";
import { useEvents, useMe } from "../api/queries";
import { TopicSheet } from "../features/topics/TopicSheet";
import { ErrorBoundary } from "../ui/ErrorBoundary";
import { ToastProvider } from "../ui/Toast";
import { Ctx, type AppCtx } from "./context";
import { Sidebar } from "./Sidebar";
import { TabBar } from "./TabBar";

/** The signed-in frame of the app: navigation, the screen, the "Novo tópico" sheet and the live updates. */
export function Shell() {
  const me = useMe();
  const [adding, setAdding] = useState(false);
  useEvents(!!me.data);

  // the N shortcut opens "Novo tópico", as in the design
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.key.toLowerCase() === "n" && !e.metaKey && !e.ctrlKey && !/INPUT|TEXTAREA|SELECT/.test(el.tagName) && !document.querySelector("dialog[open]")) {
        e.preventDefault();
        setAdding(true);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);

  const ctx = useMemo<AppCtx | null>(() => (me.data ? { user: me.data.user, isAdmin: me.data.is_admin, openNewTopic: () => setAdding(true) } : null), [me.data]);

  if (isUnauthenticated(me.error)) return <Navigate to="/login" replace />;
  if (me.error) return <Failed onRetry={() => me.refetch()} />;
  if (!ctx) return <div className="main"><div className="skeleton" /><div className="skeleton" style={{ width: "40%" }} /></div>;

  return (
    <ToastProvider>
      <Ctx.Provider value={ctx}>
        <div className="app">
          <Sidebar onAdd={() => setAdding(true)} />
          <main className="main"><ErrorBoundary><Outlet /></ErrorBoundary></main>
        </div>
        <TabBar onAdd={() => setAdding(true)} />
        <TopicSheet topic={adding ? "new" : null} onClose={() => setAdding(false)} />
      </Ctx.Provider>
    </ToastProvider>
  );
}

/** A screen the app cannot show: says why and always offers a way out (sign out), plus a retry. */
function Failed({ onRetry }: { onRetry: () => void }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  async function signOut() {
    await api.post("/auth/logout").catch(() => undefined);
    qc.clear();
    navigate("/login", { replace: true });
  }
  return (
    <div className="main empty">
      <p>Não foi possível carregar seus dados. Confira a conexão e tente de novo.</p>
      <button type="button" className="btn" onClick={onRetry}>Tentar de novo</button>
      <button type="button" className="btn ghost" onClick={() => void signOut()}>Sair</button>
    </div>
  );
}
