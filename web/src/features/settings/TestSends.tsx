import { api } from "../../api/client";
import type { Settings } from "../../api/types";
import { ListGroup, ListRow } from "../../ui/ListGroup";
import { useSend } from "./useSend";

/** The two test sends, one row right below the other in the same group: a push to the phone, then the digest to the e-mail. */
export function TestSends({ s }: { s: Settings }) {
  const push = useSend();
  const digest = useSend();
  const address = s.digest_to || s.account_email;
  return (
    <section aria-labelledby="tests-title">
      <h3 className="group-title" id="tests-title">Testar o envio</h3>
      <ListGroup>
        <ListRow
          label={<>Enviar notificação de teste<span className="meta">Se não chegou, confira o servidor e o código.</span></>}
          value={push.busy ? "Enviando…" : undefined}
          onClick={() => void push.send(() => api.post("/settings/ntfy-test"), "Notificação de teste enviada")}
          disabled={push.busy} chevron={!push.busy}
        />
        <ListRow
          label="Enviar resumo de teste"
          value={digest.busy ? "Enviando…" : undefined}
          onClick={() => void digest.send(() => api.post("/settings/digest-test"), `Resumo de teste enviado para ${address}. Veja seu e-mail.`)}
          disabled={digest.busy || !s.digest_configured} chevron={!digest.busy && s.digest_configured}
        />
      </ListGroup>
    </section>
  );
}
