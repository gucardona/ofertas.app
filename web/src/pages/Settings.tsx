import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import { useSettings } from "../api/queries";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { PasswordSheet } from "../features/account/PasswordSheet";
import { errorMessage, useAction } from "../hooks/useAction";
import { setTheme, storedTheme, type Theme } from "../lib/theme";
import { ListGroup, ListRow } from "../ui/ListGroup";
import { Segmented } from "../ui/Segmented";
import { Switch } from "../ui/Switch";
import { useToast } from "../ui/Toast";

/** Ajustes: the account (name, e-mail, password), the alerts (test push, digest, Claude use), the theme and sign out. */
export function Settings() {
  return (
    <>
      <PageBar />
      <h1 className="page-title">Ajustes</h1>
      <div className="screen">
        <Profile />
        <Alerts />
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

function Alerts() {
  const settings = useSettings();
  const { run } = useAction();
  const toast = useToast();
  const [hour, setHour] = useState<string | null>(null);
  const [problem, setProblem] = useState("");
  const [sending, setSending] = useState(false);
  const [sendingDigest, setSendingDigest] = useState(false);
  const s = settings.data;
  if (!s) return null;

  /** One push at a time: the row is disabled while it is out, and a failure offers to try again from the toast. */
  async function sendTest() {
    if (sending) return;
    setSending(true);
    try {
      await api.post("/settings/ntfy-test");
      toast("Notificação de teste enviada");
    } catch (e) {
      toast(errorMessage(e), { action: { label: "Tentar de novo", run: () => void sendTest() } });
    } finally {
      setSending(false);
    }
  }

  /** The same for the test digest: it goes to the e-mail address of the digest, and the toast says to look there. */
  async function sendDigestTest() {
    if (sendingDigest) return;
    setSendingDigest(true);
    try {
      await api.post("/settings/digest-test");
      toast("Resumo de teste enviado. Veja seu e-mail.");
    } catch (e) {
      toast(errorMessage(e), { action: { label: "Tentar de novo", run: () => void sendDigestTest() } });
    } finally {
      setSendingDigest(false);
    }
  }

  function saveHour() {
    if (hour === null) return;
    const n = Number(hour);
    setHour(null);
    if (hour.trim() === "" || !Number.isInteger(n) || n < 0 || n > 23) return setProblem("Escolha uma hora entre 0 e 23.");
    setProblem("");
    if (n !== s?.digest_hour) void run(() => api.put("/settings", { digest_hour: n }), "Horário salvo");
  }

  return (
    <>
      <ListGroup>
        <ListRow label="Enviar notificação de teste" value={sending ? "Enviando…" : undefined} onClick={() => void sendTest()} disabled={sending} chevron={!sending} />
        <ListRow
          label="Resumo diário por e-mail"
          value={s.digest_configured ? undefined : "E-mail não configurado no servidor"}
          trailing={<Switch label="Resumo diário por e-mail" checked={s.digest_enabled} disabled={!s.digest_configured} onChange={(v) => void run(() => api.put("/settings", { digest_enabled: v }))} />}
        />
        <div className="list-row">
          <label htmlFor="digest-hour" className="lr-label">Hora do resumo</label>
          <input
            id="digest-hour" className="desc-input hour-input" type="text" inputMode="numeric" maxLength={2} autoComplete="off"
            disabled={!s.digest_configured} aria-invalid={problem ? true : undefined} aria-describedby={problem ? "digest-hour-error" : undefined}
            value={hour ?? s.digest_hour} onChange={(e) => setHour(e.target.value)} onBlur={saveHour}
          />
          <span className="muted" aria-hidden="true">h</span>
        </div>
        <ListRow
          label="Enviar resumo de teste"
          value={sendingDigest ? "Enviando…" : undefined}
          onClick={() => void sendDigestTest()} disabled={sendingDigest || !s.digest_configured} chevron={!sendingDigest && s.digest_configured}
        />
        <div className="list-row"><span className="lr-label">Claude hoje: {s.review_calls_today} de {s.review_daily_cap} consultas</span></div>
      </ListGroup>
      {problem && <p className="error" id="digest-hour-error" role="alert">{problem}</p>}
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
