import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect } from "react";
import { api } from "./client";
import type { Collect, Review, DealsResponse, DealStatus, Me, Person, Settings, Source, Topic } from "./types";

// Every query of the app's data (deals, topics, sources) has a key that starts with "data", so a single
// invalidation refreshes all of it.

export const useMe = () => useQuery({ queryKey: ["me"], queryFn: () => api.get<Me>("/me"), staleTime: 60_000 });

/** Refreshes the app's data and `me`. */
export function useRefresh() {
  const qc = useQueryClient();
  return useCallback(() => {
    void qc.invalidateQueries({ queryKey: ["data"] });
    void qc.invalidateQueries({ queryKey: ["me"] });
  }, [qc]);
}

/**
 * Keeps every tab in sync: one stream per signed-in user tells it when anything they can see changed
 * (in this tab or in another one). Also catches up after a reconnect and when the page
 * comes back after a while hidden. The browser reconnects the SSE by itself.
 */
export function useEvents(enabled: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      clearTimeout(timer); // trailing debounce: a burst of notices becomes one round of refetches
      timer = setTimeout(async () => {
        void qc.invalidateQueries({ queryKey: ["data"] });
        void qc.invalidateQueries({ queryKey: ["me"] });
        void qc.invalidateQueries({ queryKey: ["collect"] });
      }, 150);
    };

    let es: EventSource | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let wait = 5_000;
    const connect = () => {
      clearTimeout(retry);
      const reopening = es !== undefined;
      let opened = false;
      const source = new EventSource("/api/events", { withCredentials: true });
      es = source;
      source.onmessage = refresh;
      source.onopen = () => {
        // a reconnect: whatever changed while disconnected was never announced
        if (opened || reopening) refresh();
        opened = true;
        wait = 5_000;
      };
      source.onerror = () => {
        // the browser retries network drops by itself, but gives up for good when a reconnect gets a non-200
        // (a 502 during a deploy, a 401 once the session is gone); a 401 ends up at the login, which unmounts this
        if (source.readyState !== EventSource.CLOSED) return;
        source.close();
        retry = setTimeout(connect, wait);
        wait = Math.min(wait * 2, 30_000);
      };
    };
    connect();

    let hiddenAt = 0;
    const onVisibility = () => {
      if (document.hidden) {
        hiddenAt = Date.now();
        return;
      }
      if (es?.readyState === EventSource.CLOSED) connect();
      else if (hiddenAt && Date.now() - hiddenAt > 30_000) refresh(); // a sleeping device may have missed notices
    };
    document.addEventListener("visibilitychange", onVisibility);

    return () => {
      es?.close();
      clearTimeout(timer);
      clearTimeout(retry);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [enabled, qc]);
}

/** `topic` 0 means every topic. */
export const useDeals = (topic: number, status: DealStatus) =>
  useQuery({
    queryKey: ["data", "deals", topic, status],
    queryFn: () => api.get<DealsResponse>(`/deals?status=${status}${topic ? `&topic=${topic}` : ""}`),
    placeholderData: keepPreviousData, // switching filter keeps the list (and the counter) until the new one arrives
  });

export const useTopics = () =>
  useQuery({ queryKey: ["data", "topics"], queryFn: async () => (await api.get<{ topics: Topic[] }>("/topics")).topics, staleTime: 60_000 });

export const useSources = () =>
  useQuery({ queryKey: ["data", "sources"], queryFn: async () => (await api.get<{ sources: Source[] }>("/sources")).sources });

/** The people with an account; only the administrator may ask. */
export const usePeople = () =>
  useQuery({ queryKey: ["data", "people"], queryFn: async () => (await api.get<{ users: Person[] }>("/users")).users });

export const useSettings = () => useQuery({ queryKey: ["data", "settings"], queryFn: () => api.get<Settings>("/settings") });

/** The fetch loop: polled every `runningMs` while a round runs (so the end shows quickly), every `idleMs` otherwise. */
export const useCollect = (runningMs: number, idleMs: number) =>
  useQuery({
    queryKey: ["collect"],
    queryFn: () => api.get<Collect>("/collect"),
    refetchInterval: (q) => (q.state.data?.running ? runningMs : idleMs),
  });

/** Whether Claude is reviewing, for the note on top of "Em análise". */
export const useReview = (enabled: boolean) =>
  useQuery({ queryKey: ["data", "review"], queryFn: () => api.get<Review>("/review"), enabled, refetchInterval: 60_000 });
