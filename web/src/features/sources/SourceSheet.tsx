import { useState } from "react";
import { ApiError, api, generalError } from "../../api/client";
import type { Source } from "../../api/types";
import { useAction, useUndo } from "../../hooks/useAction";
import { ConfirmButton } from "../../ui/ConfirmButton";
import { Sheet } from "../../ui/Sheet";
import { useToast } from "../../ui/Toast";

/** Add a Telegram channel (`"new"`) or look at, and delete, one already listed; closed while `source` is null. */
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

function NewChannel({ onClose }: { onClose: () => void }) {
  const { run, busy } = useAction();
  const [handle, setHandle] = useState("");
  const [problem, setProblem] = useState("");
  const [general, setGeneral] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    const clean = handle.trim().replace(/^@/, "");
    setGeneral("");
    if (!clean) return setProblem("Informe o @ do canal.");
    setProblem("");
    const ok = await run(() => api.post("/sources", { handle: clean }).catch((e) => {
      if (e instanceof ApiError) {
        setProblem(e.fields.handle ?? "");
        setGeneral(e.fields.handle ? generalError(e, ["handle"]) : e.message);
      } else setGeneral("Sem conexão. Tente de novo.");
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
      {general && <p className="error" role="alert">{general}</p>}
      <p className="muted lead">O canal precisa ter prévia pública (t.me/s/canal).</p>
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
    toast("Fonte excluída", { action: undo(() => api.post("/sources", { handle: source.handle })) });
    onClose();
  }

  return (
    <div>
      <Head title={source.name} onClose={onClose} />
      <p className="muted lead">@{source.handle}</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="actions">
        <ConfirmButton className="btn ghost full" confirmClassName="btn danger full" label="Excluir fonte" confirmLabel="Confirmar exclusão" disabled={busy} onConfirm={() => void remove()} />
      </div>
    </div>
  );
}
