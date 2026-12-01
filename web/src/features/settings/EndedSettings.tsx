import type { Settings } from "../../api/types";
import { api } from "../../api/client";
import { useAction } from "../../hooks/useAction";
import { ListGroup } from "../../ui/ListGroup";

/** The choices of the limit, in days; 0 is "never hide". */
const CHOICES: { days: number; label: string }[] = [
  { days: 1, label: "1 dia" },
  { days: 3, label: "3 dias" },
  { days: 7, label: "7 dias" },
  { days: 15, label: "15 dias" },
  { days: 30, label: "30 dias" },
  { days: 0, label: "Nunca esconder" },
];

/** How long an ended deal stays in the person's list: one select under the "Ofertas" heading of Ajustes, saved as soon as it changes. */
export function EndedSettings({ s }: { s: Settings }) {
  const { run, error } = useAction();
  return (
    <>
      <ListGroup>
        <div className="list-row stacked">
          <label htmlFor="ended-ttl" className="lr-label">Ofertas encerradas</label>
          <select
            id="ended-ttl" className="desc-input" value={s.ended_ttl_days} aria-invalid={error ? true : undefined}
            aria-describedby={`ended-ttl-sub${error ? " ended-ttl-error" : ""}`}
            onChange={(e) => void run(() => api.put("/settings", { ended_ttl_days: Number(e.target.value) }), "Ofertas encerradas salvo")}
          >
            {CHOICES.map((c) => <option key={c.days} value={c.days}>{c.label}</option>)}
          </select>
          <span className="meta" id="ended-ttl-sub">Por quanto tempo uma oferta encerrada fica na sua lista.</span>
        </div>
      </ListGroup>
      {error && <p className="error" id="ended-ttl-error" role="alert">{error}</p>}
    </>
  );
}
