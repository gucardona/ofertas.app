import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api } from "../../api/client";
import { useCollect } from "../../api/queries";
import { errorMessage } from "../../hooks/useAction";
import { since } from "../../lib/time";
import { useToast } from "../../ui/Toast";

/** The local wall-clock time of an ISO timestamp, "17:45". */
export const clockOf = (iso: string) => new Date(iso).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });

/**
 * When the next fetch of the sources is, when the last one ran, and "Buscar agora" to start one at once.
 * Hidden when collection is off on the server. When a round ends, the deals and the sources are refetched.
 */
export function CollectBar({ pollRunningMs = 2_000, pollIdleMs = 30_000 }: { pollRunningMs?: number; pollIdleMs?: number }) {
  const qc = useQueryClient();
  const toast = useToast();
  const collect = useCollect(pollRunningMs, pollIdleMs);
  const [asking, setAsking] = useState(false);
  const running = !!collect.data?.running;
  const wasRunning = useRef(false);
  const lastRun = useRef<string | null | undefined>(undefined);

  useEffect(() => {
    if (wasRunning.current && !running) void qc.invalidateQueries({ queryKey: ["data"] });
    wasRunning.current = running;
  }, [running, qc]);

  // A round the live connection did not announce (it was down, or the round ended between two polls) still shows up
  // as a new last_run_at: refetch the deals then. The first value seen is the baseline, not a change.
  const lastRunAt = collect.data?.last_run_at ?? null;
  useEffect(() => {
    if (!collect.data) return;
    if (lastRun.current !== undefined && lastRun.current !== lastRunAt) void qc.invalidateQueries({ queryKey: ["data"] });
    lastRun.current = lastRunAt;
  }, [collect.data, lastRunAt, qc]);

  const c = collect.data;
  if (!c?.enabled) return null;

  async function runNow() {
    setAsking(true);
    try {
      await api.post("/collect/run", {});
      wasRunning.current = true; // a short round can end before the next poll sees it running
      await qc.invalidateQueries({ queryKey: ["collect"] });
    } catch (e) {
      toast(errorMessage(e));
    } finally {
      setAsking(false);
    }
  }

  const busy = running || asking;
  const text = c.paused
    ? "Buscas pausadas pelo administrador"
    : busy || !c.next_run_at || !c.last_run_at
    ? "Buscando…"
    : `Próxima busca às ${clockOf(c.next_run_at)} · última ${since(c.last_run_at)}`;
  return (
    <div className="collect-bar">
      <p className="meta" aria-live="polite">{text}</p>
      <button type="button" className="chip" disabled={busy || c.paused} onClick={() => void runNow()}>{busy ? "Buscando…" : "Buscar agora"}</button>
    </div>
  );
}
