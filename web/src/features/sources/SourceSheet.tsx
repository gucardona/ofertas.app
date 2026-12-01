import { useState } from "react";
import { ApiError, api } from "../../api/client";
import type { Source } from "../../api/types";
import { useAction, useUndo } from "../../hooks/useAction";
import { ConfirmButton } from "../../ui/ConfirmButton";
import { Sheet } from "../../ui/Sheet";
import { useToast } from "../../ui/Toast";

/** Follow a Telegram channel (`"new"`) or look at, and unfollow, one already listed; closed while `source` is null. */
export function SourceSheet({ source, onClose }: { source: Source | "new" | null; onClose: () => void }) {
  return (
    <Sheet open={source !== null} onClose={onClose} label={source === "new" ? "Canal do Telegram" : "Editar fonte"}>
      {source === "new" && <NewChannel onClose={onClose} />}
      {source && source !== "new" && <Channel source={source} onClose={onClose} />}
    </Sheet>
  );
}

function Head({ title, onClose }: { title: string; onClose: () => void }) {
  return (
    <div className="sheet-head">
      <h2 className="sheet-title">{title}</h2>
      <button type="button" className="icon-btn" onClick={onClose} aria-label="Fechar">✕</button>
    </div>
  );
}

/** The follow form: the field takes the channel as typed and the server reads the format, so every refusal comes back in its words and is shown under the field. */
function NewChannel({ onClose }: { onClose: () => void }) {
  const { run, busy } = useAction();
  const [handle, setHandle] = useState("");
  const [problem, setProblem] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    const typed = handle.trim();
    if (!typed) return setProblem("Informe o @ do canal.");
    setProblem("");
    const ok = await run(() => api.post("/sources", { handle: typed }).catch((e) => {
      setProblem(e instanceof ApiError ? (e.fields.handle ?? e.message) : "Sem conexão. Tente de novo.");
      throw e;
    }), "Canal adicionado");
    if (ok) onClose();
  }

  return (
    <form onSubmit={submit} noValidate>
      <Head title="Canal do Telegram" onClose={onClose} />
      <div className="field-row">
        <label htmlFor="source-handle" className="lr-label">@ do canal</label>
        <input
          id="source-handle" className="desc-input" placeholder="@canal" autoCapitalize="none" autoComplete="off" spellCheck={false} data-autofocus
          aria-invalid={problem ? true : undefined} aria-describedby={problem ? "source-handle-error" : undefined}
          value={handle} onChange={(e) => setHandle(e.target.value)}
        />
      </div>
      {problem && <p className="error" id="source-handle-error" role="alert">{problem}</p>}
      <div role="group" aria-label="O que pode adicionar" className="muted lead">
        <h3 className="meta">O que pode adicionar</h3>
        <p>Canais públicos do Telegram que mostram uma prévia na web (a página t.me/s/nomedocanal lista as postagens). Aceita:</p>
        <ul>
          {["@canal", "canal", "t.me/canal", "https://t.me/canal", "https://t.me/s/canal"].map((f) => <li key={f}><code>{f}</code></li>)}
        </ul>
        <p>Não funcionam: grupos e conversas privadas, links de convite, WhatsApp e sites.</p>
      </div>
      <div className="actions">
        <button type="submit" className="btn full" disabled={busy}>{busy ? "Verificando…" : "Adicionar"}</button>
      </div>
    </form>
  );
}

function Channel({ source, onClose }: { source: Source; onClose: () => void }) {
  const { run, busy, error } = useAction();
  const toast = useToast();
  const undo = useUndo();

  async function remove() {
    if (!(await run(() => api.del(`/sources/${source.id}`)))) return;
    toast("Você deixou de seguir este canal", { action: undo(() => api.post("/sources", { handle: source.handle })) });
    onClose();
  }

  return (
    <div>
      <Head title={source.name} onClose={onClose} />
      <p className="muted lead">@{source.handle}</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <ConfirmButton className="btn ghost full" confirmClassName="btn danger full" label="Deixar de seguir" confirmLabel="Confirmar" disabled={busy} onConfirm={() => void remove()} />
      </div>
    </div>
  );
}
