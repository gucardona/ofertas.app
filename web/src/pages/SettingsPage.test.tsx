import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";
import { Ctx } from "../app/context";
import { appCtx, mockFetch } from "../test/fixtures";
import { ToastProvider } from "../ui/Toast";
import { Settings } from "./Settings";

function renderSettings() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={["/ajustes"]}>
        <Routes>
          <Route path="/ajustes" element={<ToastProvider><Ctx.Provider value={appCtx()}><Settings /></Ctx.Provider></ToastProvider>} />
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
    expect(fetch.mock.calls[0][0]).toBe("/api/auth/logout");
    expect(fetch.mock.calls[0][1]!.method).toBe("POST");
  });

  it("signing out works even if the call fails (offline)", async () => {
    const fetch = mockFetch();
    fetch.mockRejectedValue(new Error("offline"));
    const user = renderSettings();
    await user.click(screen.getByRole("button", { name: "Sair" }));
    await waitFor(() => expect(screen.getByText("tela de login")).toBeTruthy());
  });
});
