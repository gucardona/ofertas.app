import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";
import { Ctx } from "../app/context";
import type { Settings as SettingsData } from "../api/types";
import { appCtx, bodyOf, mockFetch as rawMockFetch } from "../test/fixtures";
import { ToastProvider } from "../ui/Toast";
import { Settings } from "./Settings";

const settings: SettingsData = { digest_enabled: true, digest_hour: 20, digest_to: "", account_email: "ana@example.com", push_topic: "codigo-da-ana", ntfy_server: "https://ntfy.sh", review_calls_today: 12, review_daily_cap: 60, digest_configured: true, ended_ttl_days: 3 };

/** Answers GET /api/settings with `settings` (or `over` of it), and everything else with `reply`. */
function mockFetch(reply: Parameters<typeof rawMockFetch>[0] = {}, over: Partial<SettingsData> = {}) {
  return rawMockFetch((url, init) => (url === "/api/settings" && init.method === "GET" ? { body: { ...settings, ...over } } : typeof reply === "function" ? reply(url, init) : reply));
}

function renderSettings(ctx = appCtx()) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/ajustes"]}>
        <Routes>
          <Route path="/ajustes" element={<ToastProvider><Ctx.Provider value={ctx}><Settings /></Ctx.Provider></ToastProvider>} />
          <Route path="/login" element={<p>tela de login</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return userEvent.setup();
}

beforeEach(() => {
  localStorage.clear();
  delete document.documentElement.dataset.theme;
});

describe("Settings", () => {
  it("shows the Administração group with the people to an administrator only", async () => {
    const fetch = rawMockFetch((url, init) => (url === "/api/settings" && init.method === "GET" ? { body: settings } : url === "/api/collect" ? { body: { enabled: true, running: false, paused: false, interval_minutes: 5, last_run_at: null, next_run_at: null } } : url === "/api/users" ? { body: { users: [{ id: 1, name: "Ana Souza", email: "ana@example.com", is_admin: true, created_at: "2026-11-30T10:00:00Z" }] } } : {}));
    renderSettings(appCtx({ isAdmin: true }));
    expect(screen.getByRole("heading", { level: 2, name: "Administração" })).toBeTruthy();
    expect(await screen.findByText("Remove também os tópicos e o histórico. Não dá para desfazer.")).toBeTruthy();
    expect(fetch.mock.calls.some((c) => c[0] === "/api/users")).toBe(true);
    expect(await screen.findByRole("switch", { name: "Pausar buscas" })).toBeTruthy();
    expect(screen.getByLabelText("Intervalo de busca")).toBeTruthy();
  });

  it("shows no Administração group, and never asks for the people, to anyone else", async () => {
    const fetch = mockFetch();
    renderSettings();
    await screen.findByText("Consultas do app hoje: 12 de 60");
    expect(screen.queryByRole("heading", { name: "Administração" })).toBeNull();
    expect(fetch.mock.calls.some((c) => c[0] === "/api/users")).toBe(false);
    expect(screen.queryByRole("switch", { name: "Pausar buscas" })).toBeNull();
    expect(screen.queryByLabelText("Intervalo de busca")).toBeNull();
    expect(fetch.mock.calls.some((c) => c[0] === "/api/collect")).toBe(false);
  });

  it("has a single h1 and shows who you are", () => {
    mockFetch();
    renderSettings();
    expect(screen.getAllByRole("heading", { level: 1 }).map((h) => h.textContent)).toEqual(["Ajustes"]);
    expect(screen.getByText("ana@example.com")).toBeTruthy();
  });

  it("renames you, only once the name changed", async () => {
    const fetch = mockFetch((_u, init) => ({ body: init.method === "PATCH" ? { id: 1, name: "Aninha", email: "ana@example.com" } : {} }));
    const user = renderSettings();
    const input = screen.getByLabelText("Seu nome") as HTMLInputElement;
    expect(input.value).toBe("Ana Souza");
    expect(screen.queryByRole("button", { name: "Salvar nome" })).toBeNull();
    await user.clear(input);
    await user.type(input, "Aninha");
    await user.click(screen.getByRole("button", { name: "Salvar nome" }));
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[1]?.method === "PATCH")).toBe(true));
    const call = fetch.mock.calls.find((c) => c[1]?.method === "PATCH")!;
    expect(call[0]).toBe("/api/me");
    expect(JSON.parse(call[1]!.body as string)).toEqual({ name: "Aninha" });
  });

  it("shows the error of the API when the name is refused", async () => {
    mockFetch((_u, init) => (init.method === "PATCH" ? { status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { name: "obrigatório" } } } } : { body: {} }));
    const user = renderSettings();
    await user.clear(screen.getByLabelText("Seu nome"));
    await user.type(screen.getByLabelText("Seu nome"), " ");
    await user.click(screen.getByRole("button", { name: "Salvar nome" }));
    expect(await screen.findByText("obrigatório")).toBeTruthy();
  });

  it("changes the password from a sheet and confirms it", async () => {
    mockFetch({ status: 204 });
    const user = renderSettings();
    await user.click(screen.getByRole("button", { name: /Alterar senha/ }));
    await user.type(screen.getByLabelText("Senha atual"), "provisoria-123");
    await user.type(screen.getByLabelText("Nova senha"), "minha-senha-nova");
    await user.type(screen.getByLabelText("Repetir a nova senha"), "minha-senha-nova");
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Alterar senha" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByRole("status").textContent).toContain("Senha alterada"); // the toast of the page, once the sheet is closed
  });

  it("the chosen theme applies immediately and is remembered", async () => {
    mockFetch();
    const user = renderSettings();
    await user.click(screen.getByRole("button", { name: "Escuro" }));
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(localStorage.getItem("theme")).toBe("dark");
    expect(screen.getByRole("button", { name: "Escuro" }).getAttribute("aria-pressed")).toBe("true");
    await user.click(screen.getByRole("button", { name: "Automático" }));
    expect(document.documentElement.dataset.theme).toBeUndefined();
    expect(localStorage.getItem("theme")).toBeNull();
  });

  it("signing out ends the session and returns to the login", async () => {
    const fetch = mockFetch({ status: 204 });
    const user = renderSettings();
    await user.click(screen.getByRole("button", { name: "Sair" }));
    expect(await screen.findByText("tela de login")).toBeTruthy();
    const logout = fetch.mock.calls.find((c) => c[0] === "/api/auth/logout")!; // the settings are fetched too, so it is not the first call
    expect(logout[1]!.method).toBe("POST");
  });

  it("signing out works even if the call fails (offline)", async () => {
    const fetch = mockFetch();
    fetch.mockRejectedValue(new Error("offline"));
    const user = renderSettings();
    await user.click(screen.getByRole("button", { name: "Sair" }));
    await waitFor(() => expect(screen.getByText("tela de login")).toBeTruthy());
  });
});

describe("Settings, avisos", () => {
  it("shows how many Claude calls were used today", async () => {
    mockFetch();
    renderSettings();
    expect(await screen.findByText("Consultas do app hoje: 12 de 60")).toBeTruthy();
  });

  it("the test notification is sent and its result told in a toast", async () => {
    const fetch = mockFetch({ body: { ok: true } });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: /^Enviar notificação de teste/ }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Notificação de teste enviada"));
    const call = fetch.mock.calls.find((c) => c[0] === "/api/settings/ntfy-test")!;
    expect(call[1]?.method).toBe("POST");
  });

  it("tells the server's reason when the test notification fails", async () => {
    mockFetch({ status: 409, body: { error: { code: "conflict", message: "As notificações não estão configuradas.", fields: {} } } });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: /^Enviar notificação de teste/ }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("As notificações não estão configuradas."));
  });

  it("while the test notification is out the row is disabled and shows it, so a second tap sends no second push", async () => {
    let release: () => void = () => {};
    const fetch = mockFetch((url) => (url === "/api/settings/ntfy-test" ? { status: 204 } : {}));
    const real = fetch.getMockImplementation()!;
    fetch.mockImplementation(async (url, init) => (url === "/api/settings/ntfy-test" ? new Promise<Response>((r) => { release = () => void real(url, init).then(r); }) : real(url, init)));
    const user = renderSettings();
    const row = await screen.findByRole("button", { name: /^Enviar notificação de teste/ });
    await user.click(row);
    await waitFor(() => expect((screen.getByRole("button", { name: /^Enviar notificação de teste/ }) as HTMLButtonElement).disabled).toBe(true));
    expect(screen.getByRole("button", { name: /Enviando…/ })).toBeTruthy();
    await user.click(screen.getByRole("button", { name: /^Enviar notificação de teste/ }));
    release();
    await waitFor(() => expect((screen.getByRole("button", { name: /^Enviar notificação de teste/ }) as HTMLButtonElement).disabled).toBe(false));
    expect(fetch.mock.calls.filter((c) => c[0] === "/api/settings/ntfy-test")).toHaveLength(1);
  });

  it("a failed test notification offers Tentar de novo, which sends it again", async () => {
    let failing = true;
    const fetch = mockFetch((url) => (url === "/api/settings/ntfy-test" && failing ? { status: 502, body: { error: { code: "bad_gateway", message: "Não foi possível enviar.", fields: {} } } } : { status: 204 }));
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: /^Enviar notificação de teste/ }));
    const retry = await screen.findByRole("button", { name: "Tentar de novo" });
    failing = false;
    await user.click(retry);
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Notificação de teste enviada"));
    expect(fetch.mock.calls.filter((c) => c[0] === "/api/settings/ntfy-test")).toHaveLength(2);
  });

  it("the test digest is sent from its own row and its result told in a toast", async () => {
    const fetch = mockFetch({ body: { ok: true } });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Enviar resumo de teste" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Resumo de teste enviado para ana@example.com. Veja seu e-mail."));
    expect(fetch.mock.calls.find((c) => c[0] === "/api/settings/digest-test")?.[1]?.method).toBe("POST");
  });

  it("the test digest toast names the digest address when one is set", async () => {
    mockFetch({ body: { ok: true } }, { digest_to: "casa@example.com" });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Enviar resumo de teste" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Resumo de teste enviado para casa@example.com. Veja seu e-mail."));
  });

  it("the two test rows sit one right below the other in the same list group, with nothing between them", async () => {
    mockFetch();
    renderSettings();
    const push = await screen.findByRole("button", { name: /^Enviar notificação de teste/ });
    const digest = screen.getByRole("button", { name: "Enviar resumo de teste" });
    expect(push.parentElement).toBe(digest.parentElement);
    expect(push.parentElement!.classList.contains("list-group")).toBe(true);
    expect(push.nextElementSibling).toBe(digest);
    expect(push.textContent).toContain("Se não chegou, confira o servidor e o código.");
  });

  it("a 429 on a test send shows the server message and offers no retry", async () => {
    mockFetch({ status: 429, body: { error: { code: "rate_limited", message: "Muitas tentativas. Tente de novo em uma hora.", fields: {} } } });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Enviar resumo de teste" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Muitas tentativas. Tente de novo em uma hora."));
    expect(screen.queryByRole("button", { name: "Tentar de novo" })).toBeNull();
  });

  it("is split into the groups Conta, Ofertas and Notificações", async () => {
    mockFetch();
    renderSettings();
    expect((await screen.findAllByRole("heading", { level: 2 })).map((h) => h.textContent)).toEqual(["Conta", "Ofertas", "Notificações"]);
    expect(screen.getByRole("region", { name: "Conta" }).contains(screen.getByRole("button", { name: "Sair" }))).toBe(true);
    expect(screen.getByRole("region", { name: "Ofertas" }).contains(await screen.findByLabelText("Ofertas encerradas"))).toBe(true);
    expect(screen.getByRole("region", { name: "Notificações" }).contains(await screen.findByLabelText("Hora do resumo"))).toBe(true);
  });

  it("the test digest row is off when the e-mail is not configured on the server (the digest row above says why)", async () => {
    mockFetch({}, { digest_configured: false, digest_enabled: false });
    renderSettings();
    expect((await screen.findByRole("button", { name: /Enviar resumo de teste/ }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("a failed test digest offers Tentar de novo, and a second tap while it is out sends nothing", async () => {
    let failing = true;
    const fetch = mockFetch((url) => (url === "/api/settings/digest-test" && failing ? { status: 502, body: { error: { code: "upstream", message: "Não foi possível enviar o resumo de teste.", fields: {} } } } : { status: 200, body: { ok: true } }));
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Enviar resumo de teste" }));
    const retry = await screen.findByRole("button", { name: "Tentar de novo" });
    failing = false;
    await user.click(retry);
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Resumo de teste enviado"));
    expect(fetch.mock.calls.filter((c) => c[0] === "/api/settings/digest-test")).toHaveLength(2);
  });

  it("the hour is a text field with a numeric keyboard, not a number input with spinners", async () => {
    mockFetch();
    renderSettings();
    const hour = await screen.findByLabelText("Hora do resumo");
    expect(hour.getAttribute("type")).toBe("text");
    expect(hour.getAttribute("inputmode")).toBe("numeric");
  });

  it("leaving the hour untouched, or typing the same one, sends nothing and says nothing", async () => {
    const fetch = mockFetch({ body: {} });
    const user = renderSettings();
    const hour = await screen.findByLabelText("Hora do resumo");
    await user.click(hour);
    await user.tab();
    await user.clear(hour);
    await user.type(hour, "20");
    await user.tab();
    expect(fetch.mock.calls.some((c) => c[1]?.method === "PUT")).toBe(false);
    expect(screen.getByRole("status").textContent).toBe("");
  });

  it("saving a changed hour says Horário salvo", async () => {
    mockFetch({ body: {} });
    const user = renderSettings();
    const hour = await screen.findByLabelText("Hora do resumo");
    await user.clear(hour);
    await user.type(hour, "7");
    await user.tab();
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Horário salvo"));
  });

  it("turning the digest off sends only that field", async () => {
    const fetch = mockFetch({ body: {} });
    const user = renderSettings();
    const toggle = await screen.findByRole("switch", { name: "Resumo diário por e-mail" });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    await user.click(toggle);
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(fetch.mock.calls[put][0]).toBe("/api/settings");
    expect(bodyOf(fetch, put)).toEqual({ digest_enabled: false });
  });

  it("has the Ofertas group with the ended-deals limit, and saves a change", async () => {
    const fetch = mockFetch({ body: {} }, { ended_ttl_days: 7 });
    const user = renderSettings();
    expect(screen.getByRole("heading", { level: 2, name: "Ofertas" })).toBeTruthy();
    const select = (await screen.findByLabelText("Ofertas encerradas")) as HTMLSelectElement;
    expect(select.value).toBe("7");
    await user.selectOptions(select, "Nunca esconder");
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(bodyOf(fetch, put)).toEqual({ ended_ttl_days: 0 });
  });

  it("changing the hour sends it when the field is left", async () => {
    const fetch = mockFetch({ body: {} });
    const user = renderSettings();
    const hour = (await screen.findByLabelText("Hora do resumo")) as HTMLInputElement;
    expect(hour.value).toBe("20");
    await user.clear(hour);
    await user.type(hour, "7");
    await user.tab();
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(bodyOf(fetch, put)).toEqual({ digest_hour: 7 });
  });

  it("an hour out of range is not sent", async () => {
    const fetch = mockFetch({ body: {} });
    const user = renderSettings();
    const hour = await screen.findByLabelText("Hora do resumo");
    await user.clear(hour);
    await user.type(hour, "25");
    await user.tab();
    expect(screen.getByText("Escolha uma hora entre 0 e 23.")).toBeTruthy();
    expect(fetch.mock.calls.some((c) => c[1]?.method === "PUT")).toBe(false);
  });

  it("without e-mail configured on the server the digest cannot be switched on", async () => {
    mockFetch({}, { digest_configured: false, digest_enabled: false });
    renderSettings();
    const toggle = await screen.findByRole("switch", { name: "Resumo diário por e-mail" });
    expect((toggle as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("E-mail não configurado no servidor")).toBeTruthy();
  });

  it("after a new code is made, Mostrar shows the new one and the app link ends with it", async () => {
    let code = "codigo-da-ana";
    const fetch = rawMockFetch((url, init) => {
      if (url === "/api/settings/push-topic/rotate") { code = "codigo-novo"; return { body: { push_topic: code } }; }
      if (url === "/api/settings" && init.method === "GET") return { body: { ...settings, push_topic: code } };
      return {};
    });
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Gerar novo código de notificação" }));
    await user.click(screen.getByRole("button", { name: /Confirmar/ }));
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[0] === "/api/settings/push-topic/rotate")).toBe(true));
    await waitFor(() => expect(fetch.mock.calls.filter((c) => c[0] === "/api/settings").length).toBeGreaterThan(1));
    await user.click(await screen.findByRole("button", { name: "Mostrar código de notificação" }));
    expect(await screen.findByText("codigo-novo")).toBeTruthy();
    expect(screen.queryByText("codigo-da-ana")).toBeNull();
    expect(screen.getByRole("link", { name: "Abrir no app ntfy" }).getAttribute("href")!.endsWith("/codigo-novo")).toBe(true);
  });

  it("a 429 on the new code and on the push test row shows the server message and offers no retry", async () => {
    const limited = { status: 429, body: { error: { code: "rate_limited", message: "Muitas tentativas. Tente de novo em uma hora.", fields: {} } } };
    mockFetch(limited);
    const user = renderSettings();
    await user.click(await screen.findByRole("button", { name: "Gerar novo código de notificação" }));
    await user.click(screen.getByRole("button", { name: /Confirmar/ }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Muitas tentativas. Tente de novo em uma hora."));
    expect(screen.queryByRole("button", { name: "Tentar de novo" })).toBeNull();
    await user.click(screen.getByRole("button", { name: /^Enviar notificação de teste/ }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toContain("Muitas tentativas. Tente de novo em uma hora."));
    expect(screen.queryByRole("button", { name: "Tentar de novo" })).toBeNull();
  });
});
