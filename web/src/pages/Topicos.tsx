import { useState } from "react";
import { useTopics } from "../api/queries";
import type { Topic } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { TopicSheet } from "../features/topics/TopicSheet";
import { formatReais } from "../lib/money";
import { ListGroup, ListRow } from "../ui/ListGroup";

/** "Avisa na hora · até R$ 6.000" */
const summary = (t: Topic) => [t.urgent ? "Avisa na hora" : "Só no resumo", t.max_price_cents ? `até ${formatReais(t.max_price_cents)}` : ""].filter(Boolean).join(" · ");

/** The topics: what the person wants to hear about. A row opens its sheet; the + creates one. */
export function Topicos() {
  const { openNewTopic } = useApp();
  const topics = useTopics();
  const [editing, setEditing] = useState<Topic | null>(null);

  return (
    <>
      <PageBar />
      <h1 className="page-title">Tópicos</h1>
      {topics.error ? (
        <div className="empty">
          <p>Não foi possível carregar os tópicos.</p>
          <button type="button" className="btn" onClick={() => void topics.refetch()}>Tentar de novo</button>
        </div>
      ) : !topics.data ? (
        <><div className="skeleton" /><div className="skeleton" style={{ width: "40%" }} /></>
      ) : topics.data.length === 0 ? (
        <div className="empty">
          <p>Nenhum tópico ainda. Um tópico diz o que você quer encontrar.</p>
          <button type="button" className="btn" onClick={openNewTopic}>Novo tópico</button>
        </div>
      ) : (
        <ListGroup>
          {topics.data.map((t) => (
            <ListRow
              key={t.id}
              className={t.paused ? "dim" : ""}
              label={<><span className="desc">{t.name}{t.paused && <span className="tag"> · Pausado</span>}</span>{t.path && <span className="meta">{t.path}</span>}<span className="meta">{summary(t)}</span></>}
              onClick={() => setEditing(t)}
              chevron
            />
          ))}
        </ListGroup>
      )}
      <TopicSheet topic={editing} onClose={() => setEditing(null)} />
    </>
  );
}
