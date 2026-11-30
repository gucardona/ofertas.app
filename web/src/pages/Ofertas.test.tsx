import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Deal, Source, Topic } from "../api/types";
import { appCtx, bodyOf, mockFetch, renderApp } from "../test/fixtures";
import { Ofertas } from "./Ofertas";

const gpu: Topic = { id: 7, name: "Placa de vídeo", path: "", max_price_cents: 600000, urgent: true, paused: false, all: ["rtx"], any: [], none: [] };
const ssd: Topic = { id: 8, name: "SSD", path: "", max_price_cents: null, urgent: true, paused: false, all: ["ssd"], any: [], none: [] };
const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

const deal = (over: Partial<Deal> = {}): Deal => ({
  id: 1, title: "Placa de vídeo RTX 4070 Super 12GB", store: "Kabum", url: "https://example.com/rtx", price_cents: 459900, old_price_cents: 529900,
  coupon: "", first_seen_at: minutesAgo(12), sources: ["VRL"], topic: { id: 7, name: "Placa de vídeo" }, hidden: false, ...over,
});

const source = (over: Partial<Source> = {}): Source => ({ id: 1, kind: "telegram", name: "VRL", handle: "vrl", enabled: true, last_fetch_at: minutesAgo(3), last_error: "", deals_30d: 4, exclusive_30d: 1, ...over });

interface Data { topics?: Topic[]; deals?: Deal[]; review?: Deal[]; reviewCount?: number; sources?: Source[] }
function api({ topics = [gpu, ssd], deals = [], review = [], reviewCount = review.length, sources = [source()] }: Data = {}) {
  return mockFetch((url, init) => {
    if (init.method === "POST") return { status: 204 };
    if (url === "/api/topics") return { body: { topics } };
    if (url === "/api/sources") return { body: { sources } };
    if (url.startsWith("/api/deals")) return { body: { deals: url.includes("status=review") ? review : deals, review_count: reviewCount } };
    return {};
  });
}
const dealCalls = (fetch: ReturnType<typeof mockFetch>) => fetch.mock.calls.map((c) => c[0] as string).filter((u) => u.startsWith("/api/deals"));

beforeEach(() => vi.useRealTimers());

describe("Ofertas", () => {
  it("shows a deal with its title, where and when it came from, topic and prices", async () => {
    api({ deals: [deal()] });
    renderApp(<Ofertas />);
    const link = await screen.findByRole("link", { name: /Placa de vídeo RTX 4070 Super 12GB/ });
    expect(link.getAttribute("href")).toBe("https://example.com/rtx");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.textContent).toContain("Kabum · VRL · há 12 min · Placa de vídeo");
    expect(screen.getByText("R$ 4.599,00")).toBeTruthy();
    expect(screen.getByText("R$ 5.299,00").tagName).toBe("S"); // the old price, struck through
  });

  it("says how many sources posted it when there are several", async () => {
    api({ deals: [deal({ sources: ["VRL", "KaBuM!", "Promobit"] })] });
    renderApp(<Ofertas />);
    expect((await screen.findByRole("link", { name: /Placa de vídeo RTX/ })).textContent).toContain("3 fontes");
  });

  it("does not show a price when it is unknown", async () => {
    api({ deals: [deal({ price_cents: 0, old_price_cents: 0 })] });
    renderApp(<Ofertas />);
    await screen.findByRole("link", { name: /Placa de vídeo RTX/ });
    expect(screen.queryByText(/R\$/)).toBeNull();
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

  it("hiding a deal sends the match, then offers to undo it or adjust the topic", async () => {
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
    expect(opts.more.label).toBe("Ajustar tópico");
    opts.action.run();
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[0] === "/api/matches/unhide")).toBe(true));
    const unhide = fetch.mock.calls.findIndex((c) => c[0] === "/api/matches/unhide");
    expect(bodyOf(fetch, unhide)).toEqual({ deal_id: 1, topic_id: 7 });
  });

  it("Ajustar tópico opens that topic's sheet", async () => {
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
