import { useQueryClient } from "@tanstack/react-query";
import { api } from "../../api/client";
import { useCollect } from "../../api/queries";
import { useAction } from "../../hooks/useAction";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { Switch } from "../../ui/Switch";

/** The choices of the interval, in minutes. */
const CHOICES = [1, 5, 10, 15, 30, 60, 120, 360, 1440];

/** The label of an interval: "1 minuto", "30 minutos", "2 h". A value on no list, such as 7, shows as its own minutes. */
function label(minutes: number) {
  if (minutes >= 60 && minutes % 60 === 0) return `${minutes / 60} h`;
  return minutes === 1 ? "1 minuto" : `${minutes} minutos`;
}

/**
 * The fetches of the sources, for the administrator: a switch that pauses them and how often they run, both for every
 * person, each saved as soon as it changes.
 */
export function CollectSettings() {
  const qc = useQueryClient();
  const collect = useCollect(30_000, 30_000);
  const { run, error } = useAction();
  const c = collect.data;
  if (!c) return null;

  async function save(body: { paused?: boolean; interval_minutes?: number }) {
    const ok = await run(() => api.put("/collect/config", body), "Configuração salva");
    if (ok) void qc.invalidateQueries({ queryKey: ["collect"] });
  }

  const choices = CHOICES.includes(c.interval_minutes) ? CHOICES : [...CHOICES, c.interval_minutes].sort((a, b) => a - b);
  return (
    <>
      <ListGroup>
        <ListRow
          label="Pausar buscas"
          trailing={<Switch label="Pausar buscas" checked={c.paused} onChange={(v) => void save({ paused: v })} />}
        />
        <div className="list-row stacked">
          <label htmlFor="poll-interval" className="lr-label">Intervalo de busca</label>
          <select
            id="poll-interval" className="desc-input" value={c.interval_minutes} aria-invalid={error ? true : undefined}
            aria-describedby={`poll-interval-sub${error ? " poll-interval-error" : ""}`}
            onChange={(e) => void save({ interval_minutes: Number(e.target.value) })}
          >
            {choices.map((m) => <option key={m} value={m}>{label(m)}</option>)}
          </select>
          <span className="meta" id="poll-interval-sub">Vale para todas as pessoas.</span>
        </div>
      </ListGroup>
      {error && <p className="error" id="poll-interval-error" role="alert">{error}</p>}
    </>
  );
}
