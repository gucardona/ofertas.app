import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import { useSettings } from "../api/queries";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { PasswordSheet } from "../features/account/PasswordSheet";
import { PeopleList } from "../features/people/PeopleList";
import { CollectSettings } from "../features/settings/CollectSettings";
import { DigestSettings } from "../features/settings/DigestSettings";
import { EndedSettings } from "../features/settings/EndedSettings";
import { PushSetup } from "../features/settings/PushSetup";
import { TestSends } from "../features/settings/TestSends";
import { useAction } from "../hooks/useAction";
import { setTheme, storedTheme, type Theme } from "../lib/theme";
import { ListGroup, ListRow } from "../ui/ListGroup";
import { Segmented } from "../ui/Segmented";

/** Ajustes: three groups, Conta (name, e-mail, password, theme, sign out), Ofertas (how long an ended deal stays) and Notificações (phone push, digest, test sends, app use), plus Administração (pausing the fetches and their interval, and the people, with Remover) for an administrator. */
export function Settings() {
  const { isAdmin } = useApp();
  return (
    <>
      <PageBar />
      <h1 className="page-title">Ajustes</h1>
      <div className="screen">
        <section className="sec" aria-labelledby="sec-account">
          <h2 id="sec-account">Conta</h2>
          <Profile />
          <Appearance />
          <SignOut />
        </section>
        <section className="sec" aria-labelledby="sec-deals">
          <h2 id="sec-deals">Ofertas</h2>
          <EndedDeals />
        </section>
        <section className="sec" aria-labelledby="sec-notify">
          <h2 id="sec-notify">Notificações</h2>
          <Notifications />
        </section>
        {isAdmin && (
          <section className="sec" aria-labelledby="sec-admin">
            <h2 id="sec-admin">Administração</h2>
            <CollectSettings />
            <PeopleList />
          </section>
        )}
      </div>
    </>
  );
}

function Profile() {
  const { user } = useApp();
  const rename = useAction();
  const [name, setName] = useState(user.name);
  const [changing, setChanging] = useState(false);
  return (
    <>
      <ListGroup>
        <form className="list-row" onSubmit={(e) => { e.preventDefault(); void rename.run(() => api.patch("/me", { name }), "Nome salvo"); }}>
          <label htmlFor="pname" className="lr-label">Seu nome</label>
          <input id="pname" className="desc-input" maxLength={60} autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
          {name.trim() !== user.name && <button type="submit" className="chip" disabled={rename.busy}>Salvar nome</button>}
        </form>
        <div className="list-row"><span className="lr-label">E-mail</span> <span className="lr-value">{user.email}</span></div>
        <ListRow id="row-password" label="Alterar senha" onClick={() => setChanging(true)} chevron />
      </ListGroup>
      {rename.error && <p className="error" role="alert">{rename.error}</p>}
      <PasswordSheet open={changing} onClose={() => setChanging(false)} />
    </>
  );
}

function EndedDeals() {
  const s = useSettings().data;
  return s ? <EndedSettings s={s} /> : null;
}

function Notifications() {
  const settings = useSettings();
  const s = settings.data;
  if (!s) return null;
  return (
    <>
      <PushSetup s={s} />
      <DigestSettings s={s} />
      <TestSends s={s} />
      <ListGroup>
        <div className="list-row"><span className="lr-label">Consultas do app hoje: {s.review_calls_today} de {s.review_daily_cap}</span></div>
      </ListGroup>
    </>
  );
}

function Appearance() {
  const [theme, setThemeState] = useState<Theme>(storedTheme);
  return (
    <Segmented<Theme> label="Tema" value={theme} onChange={(t) => { setThemeState(t); setTheme(t); }}
      options={[{ value: "system", label: "Automático" }, { value: "light", label: "Claro" }, { value: "dark", label: "Escuro" }]} />
  );
}

function SignOut() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  async function logout() {
    await api.post("/auth/logout").catch(() => undefined);
    qc.clear();
    navigate("/login", { replace: true });
  }
  return (
    <ListGroup className="sign-out">
      <button type="button" className="list-row danger-row" onClick={() => void logout()}>Sair</button>
    </ListGroup>
  );
}
