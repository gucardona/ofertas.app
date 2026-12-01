import { useState } from "react";
import { api } from "../../api/client";
import type { Settings } from "../../api/types";
import { useAction } from "../../hooks/useAction";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { Switch } from "../../ui/Switch";

/** The daily digest by e-mail: the address it goes to (empty = the account e-mail), the switch and the hour. */
export function DigestSettings({ s }: { s: Settings }) {
  const { run } = useAction();
  const mail = useAction();
  const [to, setTo] = useState<string | null>(null);
  const [hour, setHour] = useState<string | null>(null);
  const [problem, setProblem] = useState("");

  function saveTo() {
    if (to === null) return;
    const v = to.trim();
    if (v === s.digest_to) return setTo(null);
    void mail.run(() => api.put("/settings", { digest_to: v }), "E-mail do resumo salvo");
  }

  function saveHour() {
    if (hour === null) return;
    const n = Number(hour);
    setHour(null);
    if (hour.trim() === "" || !Number.isInteger(n) || n < 0 || n > 23) return setProblem("Escolha uma hora entre 0 e 23.");
    setProblem("");
    if (n !== s.digest_hour) void run(() => api.put("/settings", { digest_hour: n }), "Horário salvo");
  }

  return (
    <section aria-labelledby="digest-title">
      <h3 className="group-title" id="digest-title">Resumo por e-mail</h3>
      <ListGroup>
        <div className="list-row stacked">
          <label htmlFor="digest-to" className="lr-label">E-mail do resumo</label>
          <input
            id="digest-to" className="desc-input" type="email" autoComplete="off" maxLength={254} placeholder={s.account_email}
            disabled={!s.digest_configured} aria-invalid={mail.error ? true : undefined}
            aria-describedby={`digest-to-sub${mail.error ? " digest-to-error" : ""}`}
            value={to ?? s.digest_to} onChange={(e) => setTo(e.target.value)} onBlur={saveTo}
          />
          <span className="meta" id="digest-to-sub">Vazio = usa o e-mail da conta</span>
        </div>
        <ListRow
          label="Resumo diário por e-mail"
          value={s.digest_configured ? undefined : "E-mail não configurado no servidor"}
          trailing={<Switch label="Resumo diário por e-mail" checked={s.digest_enabled} disabled={!s.digest_configured} onChange={(v) => void run(() => api.put("/settings", { digest_enabled: v }))} />}
        />
        <div className="list-row">
          <label htmlFor="digest-hour" className="lr-label">Hora do resumo</label>
          <input
            id="digest-hour" className="desc-input hour-input" type="text" inputMode="numeric" maxLength={2} autoComplete="off"
            disabled={!s.digest_configured} aria-invalid={problem ? true : undefined} aria-describedby={problem ? "digest-hour-error" : undefined}
            value={hour ?? s.digest_hour} onChange={(e) => setHour(e.target.value)} onBlur={saveHour}
          />
          <span className="muted" aria-hidden="true">h</span>
        </div>
      </ListGroup>
      {mail.error && <p className="error" id="digest-to-error" role="alert">{mail.error}</p>}
      {problem && <p className="error" id="digest-hour-error" role="alert">{problem}</p>}
    </section>
  );
}
