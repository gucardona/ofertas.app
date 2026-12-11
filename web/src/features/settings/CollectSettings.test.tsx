import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Collect } from "../../api/types";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { CollectSettings } from "./CollectSettings";

const running: Collect = { enabled: true, running: false, paused: false, interval_minutes: 5, last_run_at: null, next_run_at: null };

/** Answers GET /api/collect with `state`, and a PUT with `put`. */
function setup(state: Partial<Collect> = {}, put: { status?: number; body?: unknown } = {}) {
  const fetch = mockFetch((url, init) => (init.method === "PUT" ? put : url === "/api/collect" ? { body: { ...running, ...state } } : {}));
  const r = renderApp(<CollectSettings />);
  return { ...r, fetch, user: userEvent.setup() };
}

const puts = (fetch: ReturnType<typeof mockFetch>) => fetch.mock.calls.map((c, i) => ({ c, i })).filter(({ c }) => c[1]?.method === "PUT");

describe("CollectSettings", () => {
  it("shows the switch off, the interval and what the rows mean", async () => {
    setup();
    const sw = await screen.findByRole("switch", { name: "Pausar buscas" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    const select = screen.getByLabelText("Intervalo de busca") as HTMLSelectElement;
    expect(select.value).toBe("5");
    expect(Array.from(select.options).map((o) => o.textContent)).toEqual(["1 minuto", "5 minutos", "10 minutos", "15 minutos", "30 minutos", "1 h", "2 h", "6 h", "24 h"]);
    expect(Array.from(select.options).map((o) => o.value)).toEqual(["1", "5", "10", "15", "30", "60", "120", "360", "1440"]);
    const sub = screen.getByText("Vale para todas as pessoas.");
    expect(select.getAttribute("aria-describedby")).toContain(sub.id);
  });

  it("shows the switch on while paused", async () => {
    setup({ paused: true });
    expect((await screen.findByRole("switch", { name: "Pausar buscas" })).getAttribute("aria-checked")).toBe("true");
  });

  it("shows a stored interval that is not on the list as its own option", async () => {
    setup({ interval_minutes: 7 });
    const select = (await screen.findByLabelText("Intervalo de busca")) as HTMLSelectElement;
    expect(select.value).toBe("7");
    expect(select.selectedOptions[0].textContent).toBe("7 minutos");
    expect(select.options).toHaveLength(10);
  });

  it("pauses at once and says so", async () => {
    const { user, toast, fetch } = setup();
    await user.click(await screen.findByRole("switch", { name: "Pausar buscas" }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Configuração salva"));
    const [put] = puts(fetch);
    expect(put.c[0]).toBe("/api/collect/config");
    expect(bodyOf(fetch, put.i)).toEqual({ paused: true });
  });

  it("resumes with the switch", async () => {
    const { user, fetch } = setup({ paused: true });
    await user.click(await screen.findByRole("switch", { name: "Pausar buscas" }));
    await waitFor(() => expect(puts(fetch)).toHaveLength(1));
    expect(bodyOf(fetch, puts(fetch)[0].i)).toEqual({ paused: false });
  });

  it("saves the chosen interval and says so", async () => {
    const { user, toast, fetch } = setup();
    await user.selectOptions(await screen.findByLabelText("Intervalo de busca"), "30 minutos");
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Configuração salva"));
    expect(bodyOf(fetch, puts(fetch)[0].i)).toEqual({ interval_minutes: 30 });
  });

  it("tells the server's reason when the interval is refused", async () => {
    const { user } = setup({}, { status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { interval_minutes: "Escolha entre 1 e 1440 minutos." } } } });
    const select = await screen.findByLabelText("Intervalo de busca");
    await user.selectOptions(select, "10 minutos");
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Escolha entre 1 e 1440 minutos.");
    expect(select.getAttribute("aria-invalid")).toBe("true");
    expect(select.getAttribute("aria-describedby")).toContain(alert.id);
  });

  it("tells when the change is refused for lack of permission", async () => {
    const { user } = setup({}, { status: 403, body: { error: { code: "forbidden", message: "Sem permissão para esta ação" } } });
    await user.click(await screen.findByRole("switch", { name: "Pausar buscas" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Sem permissão para esta ação");
  });
});
