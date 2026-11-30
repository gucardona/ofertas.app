import { useState } from "react";
import { api } from "../api/client";
import { useSources } from "../api/queries";
import type { Source } from "../api/types";
import { PageBar } from "../app/PageBar";
import { SourceSheet } from "../features/sources/SourceSheet";
import { useAction } from "../hooks/useAction";
import { since } from "../lib/time";
import { ListGroup } from "../ui/ListGroup";
import { Switch } from "../ui/Switch";

const status = (s: Source) => {
  if (!s.enabled) return "Desligada";
  if (s.last_error) return `Erro${s.last_fetch_at ? ` ${since(s.last_fetch_at)}` : ""} · tentando de novo`;
  return s.last_fetch_at ? `Ok · ${since(s.last_fetch_at)}` : "Ainda não verificada";
};
const stats = (s: Source) => `${s.deals_30d} ${s.deals_30d === 1 ? "oferta" : "ofertas"} em 30 dias · ${s.exclusive_30d} só desta fonte`;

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
            {sources.data.map((s) => {
              const text = (
                <>
                  <span className="desc">{s.name}</span>
                  <span className={s.enabled && s.last_error ? "meta bad" : "meta"}>{status(s)}</span>
                  <span className="meta">{stats(s)}</span>
                </>
              );
              return (
                <div key={s.id} className={`list-row source${s.enabled ? "" : " dim"}`}>
                  {s.kind === "promobit"
                    ? <span className="lr-label">{text}</span>
                    : <button type="button" className="lr-label source-main" aria-label={s.name} onClick={() => setOpen(s)}>{text}</button>}
                  <Switch label={s.name} checked={s.enabled} onChange={(enabled) => void run(() => api.put(`/sources/${s.id}`, { enabled }))} />
                </div>
              );
            })}
          </ListGroup>
          {error && <p className="error" role="alert">{error}</p>}
          <button type="button" className="chip" onClick={() => setOpen("new")}>+ Canal do Telegram</button>
        </div>
      )}
      <SourceSheet source={open} onClose={() => setOpen(null)} />
    </>
  );
}
