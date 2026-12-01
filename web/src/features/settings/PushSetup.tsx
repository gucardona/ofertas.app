import { useEffect, useRef, useState } from "react";
import { api } from "../../api/client";
import { useRefresh } from "../../api/queries";
import type { Settings } from "../../api/types";
import { ConfirmButton } from "../../ui/ConfirmButton";
import { ListGroup } from "../../ui/ListGroup";
import { useToast } from "../../ui/Toast";
import { useSend } from "./useSend";

const MASK = "••••••";

/** The host of an https server URL, or "" for anything else (the app link only works with https). */
function httpsHost(server: string): string {
  try {
    const u = new URL(server);
    return u.protocol === "https:" ? u.host : "";
  } catch {
    return "";
  }
}

/** "Notificações no celular": what to type in the ntfy app (server and notification code), the code rotation, or "Ativar" when there is no code yet. */
export function PushSetup({ s }: { s: Settings }) {
  const refresh = useRefresh();
  const { send, busy } = useSend();
  const rotate = () => send(async () => { await api.post("/settings/push-topic/rotate"); refresh(); }, "Novo código gerado. Atualize o app ntfy.");
  return (
    <section aria-labelledby="push-title">
      <h3 className="group-title" id="push-title">Notificações no celular</h3>
      {s.push_topic === null ? (
        <ListGroup>
          <div className="list-row stacked">
            <span className="lr-label">Você ainda não tem um código de notificação.</span>
            <button type="button" className="chip" disabled={busy} aria-label="Ativar notificações no celular" onClick={() => void rotate()}>Ativar</button>
          </div>
        </ListGroup>
      ) : (
        <Steps server={s.ntfy_server} code={s.push_topic} onRotate={() => void rotate()} busy={busy} />
      )}
    </section>
  );
}

function Steps({ server, code, onRotate, busy }: { server: string; code: string; onRotate: () => void; busy: boolean }) {
  const [shown, setShown] = useState(false);
  const host = httpsHost(server);
  return (
    <ListGroup>
      <div className="list-row"><span className="lr-label">1. Instale o app ntfy (Android ou iPhone).</span></div>
      <div className="list-row"><span className="lr-label">2. Toque em + e em “Usar outro servidor”.</span></div>
      <ValueRow label="3. Servidor:" value={server} copyLabel="Copiar servidor" />
      <ValueRow
        label="4. Código:" value={code} copyLabel="Copiar código de notificação"
        masked={!shown} onReveal={() => setShown(true)}
        extra={<button type="button" className="chip" aria-label={`${shown ? "Ocultar" : "Mostrar"} código de notificação`} onClick={() => setShown(!shown)}>{shown ? "Ocultar" : "Mostrar"}</button>}
      />
      {host && shown && <a className="list-row" href={`ntfys://${host}/${encodeURIComponent(code)}`}><span className="lr-label">Abrir no app ntfy</span><span className="lr-chevron" aria-hidden="true">›</span></a>}
      <div className="list-row">
        <ConfirmButton
          className="chip" label="Gerar novo código" confirmLabel="Confirmar novo código" disabled={busy}
          ariaLabel="Gerar novo código de notificação" confirmAriaLabel="Confirmar: gerar novo código de notificação"
          onConfirm={onRotate}
        />
      </div>
    </ListGroup>
  );
}

/**
 * A step with a value to type in the app: monospace, wrapping anywhere, with a copy button. A `masked` value shows dots instead
 * of the text; if the clipboard refuses, `onReveal` shows it so it can be selected by hand.
 */
function ValueRow({ label, value, copyLabel, masked = false, onReveal, extra }: {
  label: string;
  value: string;
  copyLabel: string;
  masked?: boolean;
  onReveal?: () => void;
  extra?: React.ReactNode;
}) {
  const toast = useToast();
  const ref = useRef<HTMLElement>(null);
  const [failed, setFailed] = useState(0);

  // after a refused copy the text is on screen (a render later): select it
  useEffect(() => {
    if (failed && ref.current) window.getSelection()?.selectAllChildren(ref.current);
  }, [failed]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      toast("Copiado");
    } catch {
      onReveal?.();
      setFailed((n) => n + 1);
      toast("Não foi possível copiar. Selecione o texto.");
    }
  }
  return (
    <div className="list-row stacked">
      <span className="lr-label">{label}</span>
      <code className="lr-value mono" ref={ref}>{masked ? MASK : value}</code>
      {extra}
      <button type="button" className="chip" aria-label={copyLabel} onClick={() => void copy()}>Copiar</button>
    </div>
  );
}
