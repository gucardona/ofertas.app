import { useState } from "react";
import { useSearchParams } from "react-router";
import { api } from "../api/client";
import { useDeals, useReview, useSources, useTopics } from "../api/queries";
import type { Deal, DealStatus, Review, Topic } from "../api/types";
import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";
import { CollectBar, clockOf } from "../features/collect/CollectBar";
import { DealRow } from "../features/deals/DealRow";
import { TopicSheet } from "../features/topics/TopicSheet";
import { useAction, useUndo } from "../hooks/useAction";
import { since } from "../lib/time";
import { Segmented } from "../ui/Segmented";
import { useToast } from "../ui/Toast";

/** What "Em análise" says while Claude is paused: why, when it comes back, and that the person can decide meanwhile. */
export function reviewNote(r: Review | undefined, now = new Date()): string {
  if (!r || r.state === "ok") return "";
  const meanwhile = " Enquanto isso, confirme ou descarte à mão.";
  if (r.state === "cap") return `O Claude já fez as ${r.daily_cap} consultas de hoje. Ele volta à meia-noite.${meanwhile}`;
  if (!r.resumes_at) return `O Claude atingiu o limite do seu plano. Ele volta quando o limite renovar.${meanwhile}`;
  const at = new Date(r.resumes_at);
  const day = at.toDateString() === now.toDateString() ? "" : "amanhã ";
  return `O Claude atingiu o limite do seu plano. Ele volta ${day}às ${clockOf(r.resumes_at)}.${meanwhile}`;
}

/** The matched deals, newest first: filter by topic (chips) and by Confirmadas | Em análise; hide what does not interest. */
export function Ofertas() {
  const { openNewTopic } = useApp();
  const [params, setParams] = useSearchParams();
  const topics = useTopics();
  const sources = useSources();
  const topicId = Number(params.get("t")) || 0;
  const status: DealStatus = params.get("s") === "analise" ? "review" : "confirmed";
  const deals = useDeals(topicId, status);
  const reviewState = useReview(status === "review");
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

  async function decide(d: Deal, verdict: "yes" | "no") {
    const body = { deal_id: d.id, topic_id: d.topic.id };
    if (!(await run(() => api.post("/matches/decide", { ...body, verdict })))) return;
    toast(verdict === "yes" ? "Oferta confirmada" : "Oferta descartada", { action: undo(() => api.post("/matches/undecide", body)) });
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
          <>
            {status === "review" && reviewNote(reviewState.data) && <p className="review-note" role="status">{reviewNote(reviewState.data)}</p>}
            <ul className="deals list-group">
              {list.map((d) => (
                <DealRow key={`${d.id}-${d.topic.id}`} deal={d} review={status === "review"} showTopic={topicId === 0}
                  onHide={(x) => void hide(x)} onDecide={(x, v) => void decide(x, v)} />
              ))}
            </ul>
          </>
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
