import { useState } from "react";
import { ApiError, api, generalError } from "../../api/client";
import type { Topic, TopicInput } from "../../api/types";
import { useAction } from "../../hooks/useAction";
import { nameWords } from "../../lib/terms";
import { parseReais } from "../../lib/money";
import { ChipsInput } from "../../ui/ChipsInput";
import { ConfirmButton } from "../../ui/ConfirmButton";
import { Icon } from "../../ui/Icon";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { Sheet } from "../../ui/Sheet";
import { Switch } from "../../ui/Switch";
import { useToast } from "../../ui/Toast";

/** Create (`"new"`) or edit a topic; closed while `topic` is null. */
export function TopicSheet({ topic, onClose }: { topic: Topic | "new" | null; onClose: () => void }) {
  return (
    <Sheet open={topic !== null} onClose={onClose} label={topic === "new" ? "Novo tópico" : "Editar tópico"}>
      {topic && <TopicForm key={topic === "new" ? "new" : topic.id} topic={topic} onClose={onClose} />}
    </Sheet>
  );
}

const SHOWN = ["name", "max_price_cents", "min_price_cents", "path", "all", "any", "none"];
const priceHint = "Use um valor como 6000 ou 6.000,50.";

function TopicForm({ topic, onClose }: { topic: Topic | "new"; onClose: () => void }) {
  const t = topic === "new" ? null : topic;
  const { run, busy } = useAction();
  const toast = useToast();
  const [name, setName] = useState(t?.name ?? "");
  const [price, setPrice] = useState(t?.max_price_cents ? String(t.max_price_cents / 100).replace(".", ",") : "");
  const [minPrice, setMinPrice] = useState(t?.min_price_cents ? String(t.min_price_cents / 100).replace(".", ",") : "");
  const [urgent, setUrgent] = useState(t?.urgent ?? true);
  const [paused, setPaused] = useState(t?.paused ?? false);
  const [path, setPath] = useState(t?.path ?? "");
  // on create the name's words are proposed as "Deve conter" until the person edits that list
  const [allEdited, setAllEdited] = useState<string[] | null>(t ? t.all : null);
  const [any, setAny] = useState(t?.any ?? []);
  const [none, setNone] = useState(t?.none ?? []);
  const [advanced, setAdvanced] = useState(!t);
  const [fields, setFields] = useState<Record<string, string>>({});
  const [general, setGeneral] = useState("");
  const all = allEdited ?? nameWords(name);

  const toBody = (): TopicInput | null => {
    const found: Record<string, string> = {};
    const cents = parseReais(price);
    const minCents = parseReais(minPrice);
    if (!name.trim()) found.name = "Dê um nome ao tópico.";
    if (cents === "invalid") found.max_price_cents = priceHint;
    if (minCents === "invalid") found.min_price_cents = priceHint;
    setFields(found);
    setGeneral("");
    if (Object.keys(found).length > 0 || cents === "invalid" || minCents === "invalid") return null;
    return { name: name.trim(), path: path.trim(), max_price_cents: cents, min_price_cents: minCents, urgent, paused, all, any, none };
  };

  /** Sends a write; a refusal puts each field's message under its field and opens the advanced part when it is the one that failed. */
  async function send(call: () => Promise<unknown>, done: string) {
    const ok = await run(() => call().catch((e) => {
      if (e instanceof ApiError) {
        setFields(e.fields);
        setGeneral(generalError(e, SHOWN));
        if (["path", "all", "any", "none"].some((k) => e.fields[k])) setAdvanced(true);
      } else setGeneral("Sem conexão. Tente de novo.");
      throw e;
    }), done);
    if (ok) onClose();
  }

  async function save(e: React.FormEvent) {
    e.preventDefault();
    const body = toBody();
    if (!body) return;
    await send(() => (t ? api.put(`/topics/${t.id}`, body) : api.post("/topics", body)), t ? "Tópico salvo" : "Tópico criado");
  }

  async function remove() {
    if (!t) return;
    if (await run(() => api.del(`/topics/${t.id}`))) {
      toast("Tópico excluído"); // no Desfazer: recreating would be a new topic that re-sends the deals already e-mailed
      onClose();
    }
  }

  const err = (k: string) => (fields[k] ? <p className="error" id={`topic-${k}-error`} role="alert">{fields[k]}</p> : null);
  const bad = (k: string) => ({ "aria-invalid": fields[k] ? true : undefined, "aria-describedby": fields[k] ? `topic-${k}-error` : undefined }) as const;

  return (
    <form onSubmit={save} noValidate>
      <div className="sheet-head">
        <h2 className="sheet-title">{t ? "Editar tópico" : "Novo tópico"}</h2>
        <button type="button" className="icon-btn" onClick={onClose} aria-label="Fechar">✕</button>
      </div>
      <div className="field-row">
        <label htmlFor="topic-name" className="lr-label">Nome</label>
        <input id="topic-name" className="desc-input" maxLength={80} placeholder="RTX 4070" data-autofocus {...bad("name")} value={name} onChange={(e) => setName(e.target.value)} />
      </div>
      {err("name")}
      <div className="field-row">
        <label htmlFor="topic-price" className="lr-label">Preço máximo</label>
        <span className="muted" aria-hidden="true">R$</span>
        <input id="topic-price" aria-label="Preço máximo (R$)" className="desc-input price-input" inputMode="numeric" placeholder="Sem limite" autoComplete="off" {...bad("max_price_cents")} value={price} onChange={(e) => setPrice(e.target.value)} />
      </div>
      {err("max_price_cents")}
      <div className="field-row">
        <label htmlFor="topic-min-price" className="lr-label">Preço mínimo</label>
        <span className="muted" aria-hidden="true">R$</span>
        <input id="topic-min-price" aria-label="Preço mínimo (R$)" className="desc-input price-input" inputMode="numeric" placeholder="Sem mínimo" autoComplete="off" {...bad("min_price_cents")} value={minPrice} onChange={(e) => setMinPrice(e.target.value)} />
      </div>
      {err("min_price_cents")}
      <ListGroup>
        <ListRow label="Avisar na hora" trailing={<Switch label="Avisar na hora" checked={urgent} onChange={setUrgent} />} />
        {t && <ListRow label="Pausado" trailing={<Switch label="Pausado" checked={paused} onChange={setPaused} />} />}
      </ListGroup>
      <ListGroup className="advanced">
        <button type="button" className="list-row" aria-expanded={advanced} onClick={() => setAdvanced(!advanced)}>
          <span className="lr-label">Opções avançadas</span>
          <span className="lr-chevron" aria-hidden="true"><Icon name={advanced ? "chevron-up" : "chevron-down"} /></span>
        </button>
        {advanced && (
          <div className="advanced-body">
            <div className="term-field">
              <label htmlFor="topic-path" className="sheet-sub">Caminho</label>
              <input
                id="topic-path" className="text-input" maxLength={120} placeholder="Ex.: Eletrônicos / TVs" {...bad("path")}
                aria-describedby={fields.path ? "topic-path-error topic-path-hint" : "topic-path-hint"}
                value={path} onChange={(e) => setPath(e.target.value)}
              />
              <p className="meta" id="topic-path-hint">Só para organizar a lista. Não muda o filtro.</p>
              {err("path")}
            </div>
            <div className="term-field">
              <label htmlFor="topic-all" className="sheet-sub">Deve conter</label>
              <ChipsInput id="topic-all" label="Deve conter" terms={all} onChange={setAllEdited} invalid={!!fields.all} describedBy={fields.all ? "topic-all-error" : undefined} />
              {err("all")}
            </div>
            <div className="term-field">
              <label htmlFor="topic-any" className="sheet-sub">Deve conter um destes</label>
              <ChipsInput id="topic-any" label="Deve conter um destes" terms={any} onChange={setAny} invalid={!!fields.any} describedBy={fields.any ? "topic-any-error" : undefined} />
              {err("any")}
            </div>
            <div className="term-field">
              <label htmlFor="topic-none" className="sheet-sub">Não pode conter</label>
              <ChipsInput id="topic-none" label="Não pode conter" terms={none} onChange={setNone} invalid={!!fields.none} describedBy={fields.none ? "topic-none-error" : undefined} />
              {err("none")}
            </div>
          </div>
        )}
      </ListGroup>
      {general && <p className="error" role="alert">{general}</p>}
      <div className="sheet-footer">
        <button type="submit" className="btn full" disabled={busy}>{busy ? "Salvando…" : t ? "Salvar" : "Criar"}</button>
      </div>
      {t && (
        <div className="actions">
          <ConfirmButton className="btn ghost full" confirmClassName="btn danger full" label="Excluir tópico" confirmLabel="Confirmar exclusão" disabled={busy} onConfirm={() => void remove()} />
        </div>
      )}
    </form>
  );
}
