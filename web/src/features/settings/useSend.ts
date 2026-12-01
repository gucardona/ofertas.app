import { useRef, useState } from "react";
import { ApiError } from "../../api/client";
import { errorMessage } from "../../hooks/useAction";
import { useToast } from "../../ui/Toast";

/**
 * One send at a time for one row: `busy` is true while its request is out and a second call meanwhile does nothing.
 * Success says `done` in a toast. A failure tells the server's reason with "Tentar de novo", except a 429 (too many
 * tries in an hour), where trying again at once would only be refused again.
 */
export function useSend() {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const out = useRef(false);

  async function send(call: () => Promise<unknown>, done: string): Promise<void> {
    if (out.current) return;
    out.current = true;
    setBusy(true);
    try {
      await call();
      toast(done);
    } catch (e) {
      if (e instanceof ApiError && e.status === 429) toast(errorMessage(e));
      else toast(errorMessage(e), { action: { label: "Tentar de novo", run: () => void send(call, done) } });
    } finally {
      out.current = false;
      setBusy(false);
    }
  }
  return { send, busy };
}
