import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Collect } from "../../api/types";
import { mockFetch, renderApp } from "../../test/fixtures";
import { CollectBar, clockOf } from "./CollectBar";

const now = new Date("2026-11-30T17:42:00Z");
const idle: Collect = { enabled: true, running: false, paused: false, interval_minutes: 5, last_run_at: "2026-11-30T17:40:00Z", next_run_at: "2026-11-30T17:45:00Z" };

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(now);
});
afterEach(() => vi.useRealTimers());

function serve(states: Collect[], run: { status: number; body?: unknown } = { status: 202 }) {
  let i = 0;
  return mockFetch((url, init) => {
    if (url === "/api/collect/run" && init.method === "POST") return run;
    if (url === "/api/collect") return { body: states[Math.min(i++, states.length - 1)] };
    return {};
  });
}

describe("CollectBar", () => {
  it("says when the next fetch is and when the last one ran", async () => {
    serve([idle]);
    renderApp(<CollectBar />);
    expect(await screen.findByText(`Próxima busca às ${clockOf(idle.next_run_at!)} · última há 2 min`)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Buscar agora" })).toHaveProperty("disabled", false);
  });

  it("says the administrator paused the fetches and does not offer Buscar agora", async () => {
    serve([{ ...idle, paused: true }]);
    renderApp(<CollectBar />);
    expect(await screen.findByText("Buscas pausadas pelo administrador")).toBeTruthy();
    expect(screen.queryByText(/Próxima busca/)).toBeNull();
    expect(screen.getByRole("button", { name: "Buscar agora" })).toHaveProperty("disabled", true);
  });

  it("stays hidden when collection is off, paused or not", async () => {
    const fetch = serve([{ ...idle, enabled: false, paused: true }]);
    renderApp(<CollectBar />);
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(screen.queryByText("Buscas pausadas pelo administrador")).toBeNull();
  });

  it("shows the clock as HH:MM", () => {
    expect(clockOf("2026-11-30T17:45:00Z")).toMatch(/^\d{2}:\d{2}$/);
  });

  it("starts a round, shows Buscando… while it runs, then the new times", async () => {
    const after: Collect = { ...idle, last_run_at: "2026-11-30T17:42:00Z", next_run_at: "2026-11-30T17:47:00Z" };
    const fetch = serve([idle, { ...idle, running: true }, after]);
    const user = userEvent.setup();
    renderApp(<CollectBar pollRunningMs={10} />);
    await user.click(await screen.findByRole("button", { name: "Buscar agora" }));
    expect(fetch.mock.calls.some(([u, i]) => u === "/api/collect/run" && i?.method === "POST")).toBe(true);
    expect(await screen.findByRole("button", { name: "Buscando…" })).toHaveProperty("disabled", true);
    expect(await screen.findByText(`Próxima busca às ${clockOf(after.next_run_at!)} · última agora`)).toBeTruthy();
  });

  it("tells to wait when asked again within a minute", async () => {
    serve([idle], { status: 429, body: { error: { code: "too_soon", message: "Aguarde um minuto para buscar de novo." } } });
    const user = userEvent.setup();
    const { toast } = renderApp(<CollectBar />);
    await user.click(await screen.findByRole("button", { name: "Buscar agora" }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Aguarde um minuto para buscar de novo."));
    expect(screen.getByRole("button", { name: "Buscar agora" })).toHaveProperty("disabled", false);
  });

  it("refreshes the deals when a round ran that it did not start, even with the live connection down", async () => {
    const next: Collect = { ...idle, last_run_at: "2026-11-30T17:45:00Z", next_run_at: "2026-11-30T17:50:00Z" };
    let polls = 0;
    mockFetch((url) => (url === "/api/collect" ? { body: polls++ === 0 ? idle : next } : {}));
    const { qc } = renderApp(<CollectBar pollIdleMs={10} />);
    const spy = vi.spyOn(qc, "invalidateQueries");
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: ["data"] }));
  });

  it("is hidden when collection is off on the server", async () => {
    const fetch = serve([{ enabled: false, running: false, paused: false, interval_minutes: 5, last_run_at: null, next_run_at: null }]);
    const { container } = renderApp(<CollectBar />);
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(container.querySelector(".collect-bar")).toBeNull();
  });
});
