import { Fragment } from "react";
import type { Deal } from "../../api/types";
import { formatCents } from "../../lib/money";
import { since } from "../../lib/time";
import { safeUrl } from "../../lib/url";
import { Icon } from "../../ui/Icon";
import { useToast } from "../../ui/Toast";

/**
 * The parts of the muted line: "Em análise" (rows under review), store, source ("3 fontes" when several posted it), time and,
 * unless the list is already one topic, the topic. Each part is its own nowrap span, so a line breaks between parts, never inside one.
 */
const metaParts = (d: Deal, review: boolean, showTopic: boolean) =>
  [
    { key: "tag", text: review ? "Em análise" : "" },
    { key: "store", text: d.store },
    { key: "sources", text: d.sources.length > 1 ? `${d.sources.length} fontes` : (d.sources[0] ?? "") },
    { key: "time", text: since(d.first_seen_at) },
    { key: "topic", text: showTopic ? d.topic.name : "" },
  ].filter((p) => p.text);

/**
 * One match. The title, meta and price are a single link to the deal; the coupon chip (copies its code) and the hide button
 * are separate controls beside it, since a control cannot live inside a link.
 */
export function DealRow({ deal, review = false, showTopic = true, onHide }: { deal: Deal; review?: boolean; showTopic?: boolean; onHide: (d: Deal) => void }) {
  const toast = useToast();
  const copy = () => {
    void navigator.clipboard?.writeText(deal.coupon).then(() => toast("Cupom copiado"), () => toast("Não foi possível copiar o cupom"));
  };
  const href = safeUrl(deal.url);
  const parts = metaParts(deal, review, showTopic);
  const content = (
    <>
      <span className="deal-text">
        <span className="deal-title">{deal.title}</span>
        <span className="meta">
          {parts.map((p, i) => (
            <Fragment key={p.key}>
              {i > 0 && " "}
              <span className={p.key === "tag" ? "meta-part tag" : "meta-part"}>{p.text}</span>
            </Fragment>
          ))}
        </span>
      </span>
      <span className="deal-price num">
        {deal.price_cents > 0 ? (
          <>
            <strong>{formatCents(deal.price_cents)}</strong>
            {deal.old_price_cents > deal.price_cents && <s className="muted">{formatCents(deal.old_price_cents)}</s>}
          </>
        ) : (
          <span className="muted">Sem preço</span>
        )}
      </span>
    </>
  );
  return (
    <li className="deal">
      <div className="deal-body">
        {href ? <a className="deal-link" href={href} target="_blank" rel="noopener noreferrer">{content}</a> : <div className="deal-link">{content}</div>}
        {deal.coupon && <button type="button" className="chip coupon" onClick={copy}>Cupom {deal.coupon}</button>}
      </div>
      <button type="button" className="icon-btn deal-hide" aria-label="Não é do meu interesse" onClick={() => onHide(deal)}><Icon name="eye-off" /></button>
    </li>
  );
}
