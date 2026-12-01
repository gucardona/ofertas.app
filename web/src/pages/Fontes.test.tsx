import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Source } from "../api/types";
import { bodyOf, mockFetch, renderApp } from "../test/fixtures";
import { Fontes } from "./Fontes";

// "há N min" is computed from the clock: freeze it (only Date, so userEvent and waitFor keep their timers)
const NOW = Date.parse("2026-11-30T12:00:00Z");
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(NOW);
});
afterEach(() => vi.useRealTimers());

const minutesAgo = (m: number) => new Date(NOW - m * 60_000).toISOString();
const vrl: Source = { id: 3, kind: "telegram", name: "VRL Melhores Promoções", handle: "vrlofertas", enabled: true, last_fetch_at: minutesAgo(3), last_error: "", deals_30d: 12, exclusive_30d: 4 };
const kabum: Source = { id: 4, kind: "telegram", name: "KaBuM!", handle: "ofertaskabum", enabled: true, last_fetch_at: minutesAgo(40), last_error: "timeout", deals_30d: 1, exclusive_30d: 0 };
const promobit: Source = { id: 5, kind: "promobit", name: "Promobit", handle: "promobit", enabled: false, last_fetch_at: null, last_error: "", deals_30d: 0, exclusive_30d: 0 };

const withSources = (sources: Source[]) => mockFetch((url, init) => (url === "/api/sources" && init.method === "GET" ? { body: { sources } } : { status: 204 }));
const rowOf = (name: string) => screen.getByRole("switch", { name }).closest(".list-row") as HTMLElement;

describe("Fontes", () => {
  it("shows each source with its status in text and its numbers", async () => {
    withSources([vrl, kabum, promobit]);
    renderApp(<Fontes />);
    await screen.findByRole("switch", { name: "VRL Melhores Promoções" });
    expect(rowOf("VRL Melhores Promoções").textContent).toContain("Ok · há 3 min");
    expect(rowOf("VRL Melhores Promoções").textContent).toContain("12 ofertas em 30 dias · 4 só desta fonte");
    expect(rowOf("KaBuM!").textContent).toContain("Erro há 40 min · tentando de novo");
    expect(rowOf("Promobit").textContent).toContain("Desligada");
  });

  it("turning a source off sends enabled false and the switch reflects the refreshed list", async () => {
    let sources = [vrl];
    const fetch = mockFetch((_url, init) => {
      if (init.method === "PUT") { sources = [{ ...vrl, enabled: false }]; return { body: {} }; }
      return { body: { sources } };
    });
    const user = userEvent.setup();
    renderApp(<Fontes />);
    await user.click(await screen.findByRole("switch", { name: "VRL Melhores Promoções" }));
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(fetch.mock.calls[put][0]).toBe("/api/sources/3");
    expect(bodyOf(fetch, put)).toEqual({ enabled: false });
    await waitFor(() => expect(screen.getByRole("switch", { name: "VRL Melhores Promoções" }).getAttribute("aria-checked")).toBe("false"));
  });

  it("a channel row opens its sheet and shows a chevron, but Promobit has neither since it cannot be deleted", async () => {
    withSources([vrl, promobit]);
    const user = userEvent.setup();
    renderApp(<Fontes />);
    await screen.findByRole("switch", { name: "Promobit" });
    expect(within(rowOf("Promobit")).queryByRole("button", { name: /Promobit/ })).toBeNull();
    expect(rowOf("Promobit").textContent).not.toContain("›");
    expect(rowOf("VRL Melhores Promoções").textContent).toContain("›");
    await user.click(within(rowOf("VRL Melhores Promoções")).getByRole("button", { name: /VRL Melhores Promoções/ }));
    const sheet = await screen.findByRole("dialog");
    expect(within(sheet).getByRole("button", { name: "Deixar de seguir" })).toBeTruthy();
  });

  it("explains how it works, always visible, and counts the channels against the limit of 15", async () => {
    withSources([vrl, kabum, promobit]);
    renderApp(<Fontes />);
    await screen.findByRole("switch", { name: "Promobit" });
    const how = screen.getByRole("region", { name: "Como funciona" });
    expect(within(how).getByText(/Cada pessoa segue os próprios canais/)).toBeTruthy();
    expect(within(how).getByText(/lê cada canal uma vez só, para todo mundo que o segue/)).toBeTruthy();
    expect(within(how).getByText(/canais públicos do Telegram com prévia na web \(t\.me\/s\/canal\)/)).toBeTruthy();
    expect(within(how).getByText(/WhatsApp e grupos não funcionam/)).toBeTruthy();
    expect(screen.getByText("3 de 15 canais")).toBeTruthy();
  });

  it("the switch is beside the channel button, not inside it, so both work from the keyboard", async () => {
    withSources([vrl]);
    renderApp(<Fontes />);
    const toggle = await screen.findByRole("switch", { name: "VRL Melhores Promoções" });
    expect(toggle.closest("button:not([role=switch])")).toBeNull();
  });

  it("Adicionar canal, the last row of the list, opens the sheet for a new channel with what can be added", async () => {
    withSources([vrl, promobit]);
    const user = userEvent.setup();
    renderApp(<Fontes />);
    const add = await screen.findByRole("button", { name: "Adicionar canal" });
    expect(add.closest(".list-group")?.lastElementChild).toBe(add);
    await user.click(add);
    expect(await screen.findByLabelText("@ do canal")).toBeTruthy();
    expect(screen.getByRole("group", { name: "O que pode adicionar" })).toBeTruthy();
  });

  it("a failed toggle is told on the screen", async () => {
    mockFetch((_url, init) => (init.method === "PUT" ? { status: 500, body: { error: { code: "internal", message: "Algo deu errado. Tente de novo." } } } : { body: { sources: [vrl] } }));
    const user = userEvent.setup();
    renderApp(<Fontes />);
    await user.click(await screen.findByRole("switch", { name: "VRL Melhores Promoções" }));
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("counts 15 of 15 channels when the person follows the most it allows", async () => {
    const many = Array.from({ length: 15 }, (_, i): Source => ({ ...vrl, id: 100 + i, name: `Canal ${i + 1}`, handle: `canal_${i + 1}` }));
    withSources(many);
    renderApp(<Fontes />);
    await screen.findByRole("switch", { name: "Canal 15" });
    expect(screen.getByText("15 de 15 canais")).toBeTruthy();
  });

  it("a failed unfollow is told in the sheet, which stays open, and the channel stays listed", async () => {
    const fetch = mockFetch((_url, init) => (init.method === "DELETE"
      ? { status: 500, body: { error: { code: "internal", message: "Algo deu errado. Tente de novo." } } }
      : { body: { sources: [vrl] } }));
    const user = userEvent.setup();
    renderApp(<Fontes />);
    await screen.findByRole("switch", { name: "VRL Melhores Promoções" });
    await user.click(within(rowOf("VRL Melhores Promoções")).getByRole("button", { name: /VRL Melhores Promoções/ }));
    const sheet = await screen.findByRole("dialog");
    await user.click(within(sheet).getByRole("button", { name: "Deixar de seguir" }));
    await user.click(within(sheet).getByRole("button", { name: "Confirmar" }));
    expect((await within(sheet).findByRole("alert")).textContent).toBe("Algo deu errado. Tente de novo.");
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(screen.queryByText("Você deixou de seguir este canal")).toBeNull();
    expect(fetch.mock.calls.some((c) => c[1]?.method === "DELETE")).toBe(true);
    expect(screen.getByRole("switch", { name: "VRL Melhores Promoções" })).toBeTruthy();
  });

  it("shows a loading bar first and a retry when the list fails", async () => {
    mockFetch({ status: 500, body: { error: { code: "internal", message: "Erro interno" } } });
    const { container } = renderApp(<Fontes />);
    expect(container.querySelector(".skeleton")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Tentar de novo" })).toBeTruthy();
  });
});
