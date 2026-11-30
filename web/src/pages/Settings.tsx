import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { PasswordSheet } from "../features/account/PasswordSheet";
import { useAction } from "../hooks/useAction";
import { setTheme, storedTheme, type Theme } from "../lib/theme";
import { ListGroup, ListRow } from "../ui/ListGroup";
import { Segmented } from "../ui/Segmented";

/** Ajustes: the account (name, e-mail, password), the theme and sign out. */
export function Settings() {
  return (
    <>
      <PageBar />
      <h1 className="page-title">Ajustes</h1>
      <div className="screen">
        <Profile />
        <Appearance />
        <SignOut />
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
