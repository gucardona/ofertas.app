import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Deal, Source, Topic } from "../api/types";
import { appCtx, bodyOf, mockFetch, renderApp } from "../test/fixtures";
import { Ofertas } from "./Ofertas";

const gpu: Topic = { id: 7, name: "Placa de vídeo", path: "", max_price_cents: 600000, min_price_cents: null, urgent: true, paused: false, all: ["rtx"], any: [], none: [] };
const ssd: Topic = { id: 8, name: "SSD", path: "", max_price_cents: null, min_price_cents: null, urgent: true, paused: false, all: ["ssd"], any: [], none: [] };
const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

const deal = (over: Partial<Deal> = {}): Deal => ({
  id: 1, title: "Placa de vídeo RTX 4070 Super 12GB", store: "Kabum", url: "https://example.com/rtx", price_cents: 459900, old_price_cents: 529900,
  coupon: "", first_seen_at: minutesAgo(12), ended_at: null, sources: ["VRL"], topic: { id: 7, name: "Placa de vídeo" }, hidden: false, ...over,
});

const source = (over: Partial<Source> = {}): Source => ({ id: 1, kind: "telegram", name: "VRL", handle: "vrl", enabled: true, last_fetch_at: minutesAgo(3), last_error: "", deals_30d: 4, exclusive_30d: 1, ...over });

interface Data { topics?: Topic[]; deals?: Deal[]; review?: Deal[]; reviewCount?: number; sources?: Source[]; reviewState?: object }
function api({ topics = [gpu, ssd], deals = [], review = [], reviewCount = review.length, sources = [source()], reviewState = { state: "ok", resumes_at: null, calls_today: 0, daily_cap: 60 } }: Data = {}) {
  return mockFetch((url, init) => {
    if (init.method === "POST") return { status: 204 };
    if (url === "/api/topics") return { body: { topics } };
    if (url === "/api/sources") return { body: { sources } };
    if (url === "/api/collect") return { body: { enabled: true, running: false, last_run_at: "2026-11-30T11:58:00Z", next_run_at: "2026-11-30T12:03:00Z" } };
    if (url === "/api/review") return { body: reviewState };
    if (url.startsWith("/api/deals")) return { body: { deals: url.includes("status=review") ? review : deals, review_count: reviewCount } };
    return {};
  });
}
const metaParts = (link: HTMLElement) => [...link.querySelectorAll(".meta-part")].map((p) => p.textContent);
const dealLinks = () => screen.queryAllByRole("link").filter((l) => l.getAttribute("aria-label") !== "Ajustes"); // the avatar is a link too
const dealCalls = (fetch: ReturnType<typeof mockFetch>) => fetch.mock.calls.map((c) => c[0] as string).filter((u) => u.startsWith("/api/deals"));

// "há N min" is computed from the clock: freeze it (only Date, so userEvent and waitFor keep their timers)
beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-11-30T12:00:00Z"));
});
afterEach(() => vi.useRealTimers());

describe("Ofertas", () => {
  it("strikes out a deal that ended and dims one that may have ended", async () => {
    api({ deals: [deal({ id: 1, ended_at: minutesAgo(5) }), deal({ id: 2, first_seen_at: minutesAgo(49 * 60) }), deal({ id: 3, first_seen_at: minutesAgo(47 * 60) })] });
    renderApp(<Ofertas />, appCtx());
    await waitFor(() => expect(dealLinks()).toHaveLength(3));
    const [ended, old, recent] = dealLinks().map((l) => l.closest("li")!);
    expect(ended.classList.contains("ended")).toBe(true);
    expect(within(ended).getByText("Encerrada")).toBeTruthy();
    expect(old.classList.contains("stale")).toBe(true);
    expect(within(old).getByText("Pode ter acabado")).toBeTruthy();
    expect(recent.classList.contains("stale") || recent.classList.contains("ended")).toBe(false);
    expect(within(recent).queryByText("Pode ter acabado")).toBeNull();
  });

  it("shows when the sources are fetched next, with a button to fetch now", async () => {
    api();
    renderApp(<Ofertas />, appCtx());
    expect(await screen.findByText(/^Próxima busca às \d{2}:\d{2} · última há 2 min$/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Buscar agora" })).toBeTruthy();
  });

  it("shows a deal with its title, where and when it came from, topic and prices", async () => {
    api({ deals: [deal()] });
    renderApp(<Ofertas />);
    const link = await screen.findByRole("link", { name: /Placa de vídeo RTX 4070 Super 12GB/ });
    expect(link.getAttribute("href")).toBe("https://example.com/rtx");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(metaParts(link)).toEqual(["Kabum", "VRL", "há 12 min", "Placa de vídeo"]);
    expect(screen.getByText("R$ 4.599,00")).toBeTruthy();
    expect(screen.getByText("R$ 5.299,00").tagName).toBe("S"); // the old price, struck through
  });

  it("says how many sources posted it when there are several", async () => {
    api({ deals: [deal({ sources: ["VRL", "KaBuM!", "Promobit"] })] });
    renderApp(<Ofertas />);
    expect((await screen.findByRole("link", { name: /Placa de vídeo RTX/ })).textContent).toContain("3 fontes");
  });

  it("says Sem preço, inside the deal link, when the price is unknown", async () => {
    api({ deals: [deal({ price_cents: 0, old_price_cents: 0 })] });
    renderApp(<Ofertas />);
    const link = await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(within(link).getByText("Sem preço")).toBeTruthy();
    expect(screen.queryByText(/R\$/)).toBeNull();
  });

  it("the whole row content is one link: title, meta and price, with the hide button and the coupon outside it", async () => {
    api({ deals: [deal({ coupon: "VERAO10" })] });
    renderApp(<Ofertas />);
    const link = await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(dealLinks()).toHaveLength(1);
    expect(link.textContent).toContain("R$ 4.599,00");
    expect(link.textContent).toContain("há 12 min");
    expect(within(link).queryByRole("button")).toBeNull();
    expect(link.contains(screen.getByRole("button", { name: "Não é do meu interesse" }))).toBe(false);
    expect(link.contains(screen.getByRole("button", { name: "Cupom VERAO10" }))).toBe(false);
  });

  it("never links an address that is not http(s)", async () => {
    api({ deals: [deal({ url: "javascript:alert(1)" })] });
    renderApp(<Ofertas />);
    await screen.findByText("Placa de vídeo RTX 4070 Super 12GB");
    expect(dealLinks()).toHaveLength(0);
  });

  it("leaves the topic out of the meta when the list is already filtered to one topic", async () => {
    const user = userEvent.setup();
    api({ deals: [deal()] });
    renderApp(<Ofertas />, appCtx(), "/?t=7");
    const link = await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(metaParts(link)).toEqual(["Kabum", "VRL", "há 12 min"]);
    await user.click(screen.getByRole("button", { name: "Todos" }));
    expect(metaParts(await screen.findByRole("link", { name: /Placa de vídeo RTX/ }))).toContain("Placa de vídeo");
  });

  it("a row under review says Em análise in its meta, as text", async () => {
    const user = userEvent.setup();
    api({ deals: [deal()], review: [deal({ id: 2, title: "Mouse gamer talvez" })], reviewCount: 1 });
    renderApp(<Ofertas />);
    expect(metaParts(await screen.findByRole("link", { name: /Placa de vídeo RTX/ }))).not.toContain("Em análise");
    await user.click(screen.getByRole("button", { name: "Em análise (1)" }));
    expect(metaParts(await screen.findByRole("link", { name: /Mouse gamer talvez/ }))[0]).toBe("Em análise");
  });

  it("a coupon chip copies the code", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const user = userEvent.setup();
    api({ deals: [deal({ coupon: "VERAO10" })] });
    const { toast } = renderApp(<Ofertas />);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    await user.click(await screen.findByRole("button", { name: "Cupom VERAO10" }));
    expect(writeText).toHaveBeenCalledWith("VERAO10");
    expect(toast).toHaveBeenCalledWith("Cupom copiado");
  });

  it("hiding a deal sends the match, then offers Desfazer or Ajustar", async () => {
    const user = userEvent.setup();
    const fetch = api({ deals: [deal()] });
    const { toast } = renderApp(<Ofertas />);
    await user.click(await screen.findByRole("button", { name: "Não é do meu interesse" }));
    await waitFor(() => expect(toast).toHaveBeenCalled());
    const post = fetch.mock.calls.findIndex((c) => c[0] === "/api/matches/hide");
    expect(fetch.mock.calls[post][1]?.method).toBe("POST");
    expect(bodyOf(fetch, post)).toEqual({ deal_id: 1, topic_id: 7 });
    const [message, opts] = toast.mock.calls[0];
    expect(message).toBe("Oferta escondida");
    expect(opts.action.label).toBe("Desfazer");
    expect(opts.more.label).toBe("Ajustar");
    opts.action.run();
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[0] === "/api/matches/unhide")).toBe(true));
    const unhide = fetch.mock.calls.findIndex((c) => c[0] === "/api/matches/unhide");
    expect(bodyOf(fetch, unhide)).toEqual({ deal_id: 1, topic_id: 7 });
  });

  it("Ajustar opens that topic's sheet", async () => {
    const user = userEvent.setup();
    api({ deals: [deal()] });
    const { toast } = renderApp(<Ofertas />);
    await user.click(await screen.findByRole("button", { name: "Não é do meu interesse" }));
    await waitFor(() => expect(toast).toHaveBeenCalled());
    toast.mock.calls[0][1].more.run();
    const sheet = await screen.findByRole("dialog", { name: "Editar tópico" });
    expect((within(sheet).getByLabelText("Nome") as HTMLInputElement).value).toBe("Placa de vídeo");
  });

  it("filters by topic with chips and asks the server for that topic only", async () => {
    const user = userEvent.setup();
    const fetch = api({ deals: [deal()] });
    renderApp(<Ofertas />);
    await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(screen.getByRole("button", { name: "Todos" }).getAttribute("aria-pressed")).toBe("true");
    await user.click(screen.getByRole("button", { name: "SSD" }));
    expect(screen.getByRole("button", { name: "SSD" }).getAttribute("aria-pressed")).toBe("true");
    await waitFor(() => expect(dealCalls(fetch)).toContain("/api/deals?status=confirmed&topic=8"));
  });

  it("under review, says Claude used today's calls and comes back at midnight", async () => {
    const user = userEvent.setup();
    api({ review: [deal({ id: 2 })], reviewCount: 1, reviewState: { state: "cap", resumes_at: "2026-12-01T03:00:00Z", calls_today: 60, daily_cap: 60 } });
    renderApp(<Ofertas />, appCtx());
    await user.click(await screen.findByRole("button", { name: "Em análise (1)" }));
    expect(await screen.findByText("O Claude já fez as 60 consultas de hoje. Ele volta à meia-noite. Enquanto isso, confirme ou descarte à mão.")).toBeTruthy();
  });

  it("under review, says Claude hit the plan's limit and when it comes back", async () => {
    const user = userEvent.setup();
    api({ review: [deal({ id: 2 })], reviewCount: 1, reviewState: { state: "plan_limit", resumes_at: "2026-11-30T15:40:00Z", calls_today: 3, daily_cap: 60 } });
    renderApp(<Ofertas />, appCtx());
    await user.click(await screen.findByRole("button", { name: "Em análise (1)" }));
    const when = new Date("2026-11-30T15:40:00Z").toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
    expect(await screen.findByText(`O Claude atingiu o limite do seu plano. Ele volta às ${when}. Enquanto isso, confirme ou descarte à mão.`)).toBeTruthy();
  });

  it("says nothing about Claude while it is working", async () => {
    const user = userEvent.setup();
    api({ review: [deal({ id: 2 })], reviewCount: 1 });
    renderApp(<Ofertas />, appCtx());
    await user.click(await screen.findByRole("button", { name: "Em análise (1)" }));
    await screen.findByRole("button", { name: "Confirmar" });
    expect(screen.queryByText(/O Claude/)).toBeNull();
  });

  it("confirms or discards a deal under review by hand, with Desfazer", async () => {
    const user = userEvent.setup();
    const fetch = api({ review: [deal({ id: 2, topic: { id: 7, name: "Placa de vídeo" } })], reviewCount: 1 });
    const { toast } = renderApp(<Ofertas />, appCtx());
    await user.click(await screen.findByRole("button", { name: "Em análise (1)" }));
    await user.click(await screen.findByRole("button", { name: "Confirmar" }));
    const decide = fetch.mock.calls.find(([u]) => u === "/api/matches/decide");
    expect(decide && JSON.parse(decide[1]!.body as string)).toEqual({ deal_id: 2, topic_id: 7, verdict: "yes" });
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Oferta confirmada", expect.objectContaining({ action: expect.objectContaining({ label: "Desfazer" }) })));

    await user.click(screen.getByRole("button", { name: "Descartar" }));
    await waitFor(() => expect(fetch.mock.calls.filter(([u]) => u === "/api/matches/decide").map(([, i]) => JSON.parse(i!.body as string).verdict)).toEqual(["yes", "no"]));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Oferta descartada", expect.anything()));
  });

  it("confirmed deals have no Confirmar or Descartar", async () => {
    api({ deals: [deal()] });
    renderApp(<Ofertas />, appCtx());
    await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(screen.queryByRole("button", { name: "Confirmar" })).toBeNull();
  });

  it("the Em análise tab shows the count and lists the deals under review", async () => {
    const user = userEvent.setup();
    const fetch = api({ review: [deal({ id: 2, title: "Mouse gamer talvez" })], reviewCount: 1 });
    renderApp(<Ofertas />);
    await user.click(await screen.findByRole("button", { name: "Em análise (1)" }));
    expect(await screen.findByRole("link", { name: /Mouse gamer talvez/ })).toBeTruthy();
    expect(dealCalls(fetch)).toContain("/api/deals?status=review");
    expect(screen.getByRole("button", { name: "Em análise (1)" }).getAttribute("aria-pressed")).toBe("true");
  });
});

describe("Ofertas, empty and loading states", () => {
  it("without topics it invites to create one", async () => {
    api({ topics: [] });
    const openNewTopic = vi.fn();
    const user = userEvent.setup();
    renderApp(<Ofertas />, appCtx({ openNewTopic }));
    expect(await screen.findByText("Crie um tópico e o app avisa quando aparecer uma oferta.")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Novo tópico" }));
    expect(openNewTopic).toHaveBeenCalled();
  });

  it("with topics but no matches it says when the sources were last checked", async () => {
    api({ sources: [source({ last_fetch_at: minutesAgo(3) }), source({ id: 2, last_fetch_at: minutesAgo(30) })] });
    renderApp(<Ofertas />);
    expect(await screen.findByText("Nenhuma oferta combinou ainda. Fontes verificadas há 3 min.")).toBeTruthy();
  });

  it("with no source checked yet it leaves the time out", async () => {
    api({ sources: [source({ last_fetch_at: null })] });
    renderApp(<Ofertas />);
    expect(await screen.findByText("Nenhuma oferta combinou ainda.")).toBeTruthy();
  });

  it("a topic filter with no result says so", async () => {
    const user = userEvent.setup();
    api();
    renderApp(<Ofertas />);
    await screen.findByText(/Nenhuma oferta combinou ainda/);
    await user.click(screen.getByRole("button", { name: "SSD" }));
    expect(await screen.findByText("Nada neste tópico ainda.")).toBeTruthy();
  });

  it("an empty Em análise says there is nothing to look at", async () => {
    const user = userEvent.setup();
    api();
    renderApp(<Ofertas />);
    await user.click(await screen.findByRole("button", { name: "Em análise (0)" }));
    expect(await screen.findByText("Nada em análise agora.")).toBeTruthy();
  });

  it("shows a loading skeleton first, and a retry when the deals fail", async () => {
    mockFetch((url) => (url === "/api/topics" ? { body: { topics: [gpu] } } : url === "/api/sources" ? { body: { sources: [] } } : { status: 500, body: { error: { code: "internal", message: "Erro interno" } } }));
    const { container } = renderApp(<Ofertas />);
    expect(container.querySelector(".skeleton")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Tentar de novo" })).toBeTruthy();
  });
});
