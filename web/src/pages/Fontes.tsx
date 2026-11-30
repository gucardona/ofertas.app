import { useState } from "react";
import { api } from "../api/client";
import { useSources } from "../api/queries";
import type { Source } from "../api/types";
import { PageBar } from "../app/PageBar";
import { SourceSheet } from "../features/sources/SourceSheet";
import { useAction } from "../hooks/useAction";
import { since } from "../lib/time";
import { Icon } from "../ui/Icon";
import { ListGroup, ListRow } from "../ui/ListGroup";
import { Switch } from "../ui/Switch";

const status = (s: Source) => {
  if (!s.enabled) return "Desligada";
  if (s.last_error) return `Erro${s.last_fetch_at ? ` ${since(s.last_fetch_at)}` : ""} · tentando de novo`;
  return s.last_fetch_at ? `Ok · ${since(s.last_fetch_at)}` : "Ainda não verificada";
};
const stats = (s: Source) => `${s.deals_30d} ${s.deals_30d === 1 ? "oferta" : "ofertas"} em 30 dias · ${s.exclusive_30d} só desta fonte`;

/** A source's row: name, status and numbers, the Switch at the right. A Telegram channel opens its sheet (chevron); Promobit is not editable, so its row is plain. */
function SourceRow({ source: s, onOpen, onToggle }: { source: Source; onOpen: () => void; onToggle: (enabled: boolean) => void }) {
  const text = (
    <>
      <span className="desc">{s.name}</span>
      <span className={s.enabled && s.last_error ? "meta bad" : "meta"}>{status(s)}</span>
      <span className="meta">{stats(s)}</span>
    </>
  );
  const toggle = <Switch label={s.name} checked={s.enabled} onChange={onToggle} />;
  const className = s.enabled ? "" : "dim";
  return s.kind === "promobit"
    ? <ListRow className={className} label={text} trailing={toggle} />
    : <ListRow className={className} label={text} onClick={onOpen} chevron trailing={toggle} />;
}

/** The deal sources: switch each on or off, see how it is doing, add a Telegram channel. */
export function Fontes() {
  const sources = useSources();
  const { run, error } = useAction();
  const [open, setOpen] = useState<Source | "new" | null>(null);

  return (
    <>
      <PageBar />
      <h1 className="page-title">Fontes</h1>
      {sources.error ? (
        <div className="empty">
          <p>Não foi possível carregar as fontes.</p>
          <button type="button" className="btn" onClick={() => void sources.refetch()}>Tentar de novo</button>
        </div>
      ) : !sources.data ? (
        <><div className="skeleton" /><div className="skeleton" style={{ width: "40%" }} /></>
      ) : (
        <div className="screen">
          <ListGroup>
            {sources.data.map((s) => <SourceRow key={s.id} source={s} onOpen={() => setOpen(s)} onToggle={(enabled) => void run(() => api.put(`/sources/${s.id}`, { enabled }))} />)}
            <ListRow label="Adicionar canal" icon={<Icon name="plus" />} onClick={() => setOpen("new")} />
          </ListGroup>
          {error && <p className="error" role="alert">{error}</p>}
        </div>
      )}
      <SourceSheet source={open} onClose={() => setOpen(null)} />
    </>
  );
}
