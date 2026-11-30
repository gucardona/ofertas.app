import type { Deal } from "../../api/types";
import { formatCents } from "../../lib/money";
import { since } from "../../lib/time";
import { useToast } from "../../ui/Toast";

/** "Loja · fonte · há 12 min · tópico", with "3 fontes" when several sources posted it. */
const meta = (d: Deal) =>
  [d.store, d.sources.length > 1 ? `${d.sources.length} fontes` : d.sources[0], since(d.first_seen_at), d.topic.name].filter(Boolean).join(" · ");

/** One match: the title opens the deal, a coupon chip copies its code, and the trailing button hides the match. */
export function DealRow({ deal, onHide }: { deal: Deal; onHide: (d: Deal) => void }) {
  const toast = useToast();
  const copy = () => {
    void navigator.clipboard?.writeText(deal.coupon).then(() => toast("Cupom copiado"), () => toast("Não foi possível copiar o cupom"));
  };
  return (
    <li className="deal">
      <div className="deal-body">
        <a className="deal-link" href={deal.url} target="_blank" rel="noopener noreferrer">
          <span className="deal-title">{deal.title}</span>
          <span className="meta">{meta(deal)}</span>
        </a>
        {deal.coupon && <button type="button" className="chip coupon" onClick={copy}>Cupom {deal.coupon}</button>}
      </div>
      {deal.price_cents > 0 && (
        <div className="deal-price num">
          <strong>{formatCents(deal.price_cents)}</strong>
          {deal.old_price_cents > deal.price_cents && <s className="muted">{formatCents(deal.old_price_cents)}</s>}
        </div>
      )}
      <button type="button" className="icon-btn deal-hide" aria-label="Não é do meu interesse" onClick={() => onHide(deal)}>✕</button>
    </li>
  );
}
