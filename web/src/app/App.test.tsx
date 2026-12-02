import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ana, mockFetch } from "../test/fixtures";
import { App } from "./App";

function renderAt(route: string) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[route]}><App /></MemoryRouter>
    </QueryClientProvider>,
  );
}

/** What the screens fetch, empty: topics, sources, deals and settings. */
const other = (url: string) => ({
  body: url === "/api/topics" ? { topics: [] }
    : url === "/api/sources" ? { sources: [] }
    : url.startsWith("/api/deals") ? { deals: [], review_count: 0 }
    : url === "/api/settings" ? { digest_enabled: true, digest_hour: 20, review_calls_today: 0, review_daily_cap: 60, digest_configured: false, ended_ttl_days: 3 }
    : {},
});

beforeEach(() => {
  vi.stubGlobal("EventSource", class { onmessage = null; close() {} });
});

describe("App routes", () => {
  it.each([
    ["/", "Ofertas"],
    ["/topicos", "Tópicos"],
    ["/fontes", "Fontes"],
    ["/ajustes", "Ajustes"],
  ])("%s shows its screen", async (route, title) => {
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana } } : other(url)));
    renderAt(route);
    expect(await screen.findByRole("heading", { level: 1, name: title })).toBeTruthy();
  });

  it("reads is_admin from /api/me: Ajustes shows Administração to an administrator and not to anyone else", async () => {
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana, is_admin: true } } : url === "/api/users" ? { body: { users: [] } } : other(url)));
    const { unmount } = renderAt("/ajustes");
    expect(await screen.findByRole("heading", { level: 2, name: "Administração" })).toBeTruthy();
    unmount();
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana, is_admin: false } } : other(url)));
    renderAt("/ajustes");
    await screen.findByRole("heading", { level: 1, name: "Ajustes" });
    expect(screen.queryByRole("heading", { name: "Administração" })).toBeNull();
  });

  it("an unknown address goes to Ofertas", async () => {
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana } } : other(url)));
    renderAt("/nao-existe");
    expect(await screen.findByRole("heading", { level: 1, name: "Ofertas" })).toBeTruthy();
  });

  it("without a session it lands on the login", async () => {
    mockFetch((url) => (url === "/api/me" ? { status: 401, body: { error: { code: "unauthenticated", message: "Faça login para continuar" } } } : other(url)));
    renderAt("/topicos");
    expect(await screen.findByRole("button", { name: "Entrar" })).toBeTruthy();
  });

  it("the + button opens the Novo tópico sheet, and Fechar closes it", async () => {
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana } } : other(url)));
    renderAt("/");
    await screen.findByRole("heading", { level: 1, name: "Ofertas" });
    await userEvent.click(screen.getAllByRole("button", { name: "Novo tópico" })[0]);
    const sheet = await screen.findByRole("dialog");
    expect(sheet.textContent).toContain("Novo tópico");
    await userEvent.click(screen.getByRole("button", { name: "Fechar" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("the N shortcut opens the sheet, except while typing", async () => {
    mockFetch((url) => (url === "/api/me" ? { body: { user: ana } } : other(url)));
    renderAt("/ajustes");
    await screen.findByRole("heading", { level: 1, name: "Ajustes" });
    await userEvent.type(screen.getByLabelText("Seu nome"), "n");
    expect(screen.queryByRole("dialog")).toBeNull();
    await userEvent.click(document.body);
    await userEvent.keyboard("n");
    expect(await screen.findByRole("dialog")).toBeTruthy();
  });

  it("a failed load offers retry and sign out", async () => {
    mockFetch((url) => (url === "/api/me" ? { status: 500, body: { error: { code: "internal", message: "Erro interno" } } } : other(url)));
    renderAt("/");
    expect(await screen.findByRole("button", { name: "Tentar de novo" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Sair" })).toBeTruthy();
  });
});
