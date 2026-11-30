import { useState } from "react";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { useDeals, useSources, useTopics } from "../api/queries";
import type { Deal, DealStatus, Topic } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { CollectBar } from "../features/collect/CollectBar";
import { DealRow } from "../features/deals/DealRow";
import { TopicSheet } from "../features/topics/TopicSheet";
import { useAction, useUndo } from "../hooks/useAction";
import { since } from "../lib/time";
import { Segmented } from "../ui/Segmented";
import { useToast } from "../ui/Toast";

/** The matched deals, newest first: filter by topic (chips) and by Confirmadas | Em análise; hide what does not interest. */
export function Ofertas() {
  const { openNewTopic } = useApp();
  const [params, setParams] = useSearchParams();
  const topics = useTopics();
  const sources = useSources();
  const topicId = Number(params.get("t")) || 0;
  const status: DealStatus = params.get("s") === "analise" ? "review" : "confirmed";
  const deals = useDeals(topicId, status);
  const { run } = useAction();
  const toast = useToast();
  const undo = useUndo();
  const [editing, setEditing] = useState<Topic | null>(null);

  const set = (key: string, value: string | null) =>
    setParams((p) => { const n = new URLSearchParams(p); if (value) n.set(key, value); else n.delete(key); return n; }, { replace: true });

  async function hide(d: Deal) {
    const body = { deal_id: d.id, topic_id: d.topic.id };
    if (!(await run(() => api.post("/matches/hide", body)))) return;
    toast("Oferta escondida", {
      action: undo(() => api.post("/matches/unhide", body)),
      more: { label: "Ajustar", run: () => setEditing(topics.data?.find((t) => t.id === d.topic.id) ?? null) },
    });
  }

  const lastFetch = (sources.data ?? []).map((s) => s.last_fetch_at).filter((t): t is string => !!t).sort().at(-1);
  const failed = topics.error || (topics.data?.length && deals.error);
  const loading = !topics.data || (topics.data.length > 0 && !deals.data);

  let body: React.ReactNode;
  if (failed) {
    body = (
      <div className="empty">
        <p>Não foi possível carregar as ofertas.</p>
        <button type="button" className="btn" onClick={() => { void topics.refetch(); void deals.refetch(); }}>Tentar de novo</button>
      </div>
    );
  } else if (loading) {
    body = <><div className="skeleton" /><div className="skeleton" style={{ width: "40%" }} /></>;
  } else if (topics.data?.length === 0) {
    body = (
      <div className="empty">
        <p>Crie um tópico e o app avisa quando aparecer uma oferta.</p>
        <button type="button" className="btn" onClick={openNewTopic}>Novo tópico</button>
      </div>
    );
  } else {
    const list = deals.data?.deals ?? [];
    body = (
      <>
        <div className="filters">
          <div className="chip-row">
            <button type="button" className="chip" aria-pressed={topicId === 0} onClick={() => set("t", null)}>Todos</button>
            {topics.data?.map((t) => (
              <button type="button" key={t.id} className="chip" aria-pressed={topicId === t.id} onClick={() => set("t", String(t.id))}>{t.name}</button>
            ))}
          </div>
          <Segmented<DealStatus> label="Situação" value={status} onChange={(v) => set("s", v === "review" ? "analise" : null)}
            options={[{ value: "confirmed", label: "Confirmadas" }, { value: "review", label: `Em análise (${deals.data?.review_count ?? 0})` }]} />
        </div>
        {list.length === 0 ? (
          <div className="empty">
            <p>
              {status === "review"
                ? "Nada em análise agora."
                : topicId
                  ? "Nada neste tópico ainda."
                  : `Nenhuma oferta combinou ainda.${lastFetch ? ` Fontes verificadas ${since(lastFetch)}.` : ""}`}
            </p>
          </div>
        ) : (
          <ul className="deals list-group">{list.map((d) => <DealRow key={`${d.id}-${d.topic.id}`} deal={d} review={status === "review"} showTopic={topicId === 0} onHide={(x) => void hide(x)} />)}</ul>
        )}
      </>
    );
  }

  return (
    <>
      <PageBar />
      <h1 className="page-title">Ofertas</h1>
      <div className="list-col"><CollectBar />{body}</div>
      <TopicSheet topic={editing} onClose={() => setEditing(null)} />
    </>
  );
}
