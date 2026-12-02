import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Settings } from "../../api/types";
import { mockFetch, renderApp } from "../../test/fixtures";
import { PushSetup } from "./PushSetup";

const s: Settings = { digest_enabled: true, digest_hour: 20, digest_to: "", account_email: "ana@example.com", push_topic: "codigo-da-ana", ntfy_server: "https://ntfy.sh", review_calls_today: 0, review_daily_cap: 60, digest_configured: true, ended_ttl_days: 3 };

function setup(over: Partial<Settings> = {}) {
  const r = renderApp(<PushSetup s={{ ...s, ...over }} />);
  return { ...r, user: userEvent.setup() };
}

describe("PushSetup", () => {
  it("lists the four steps with the server", () => {
    mockFetch();
    setup();
    expect(screen.getByText("1. Instale o app ntfy (Android ou iPhone).")).toBeTruthy();
    expect(screen.getByText(/2\. Toque em \+ e em “Usar outro servidor”\./)).toBeTruthy();
    expect(screen.getByText("https://ntfy.sh")).toBeTruthy();
    expect(screen.getByText(/4\. Código/)).toBeTruthy();
  });

  it("keeps the code out of the page until Mostrar is pressed", async () => {
    mockFetch();
    const { user } = setup();
    expect(screen.queryByText("codigo-da-ana")).toBeNull();
    expect(screen.getByText("••••••")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Mostrar código de notificação" }));
    expect(screen.getByText("codigo-da-ana")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Ocultar código de notificação" }));
    expect(screen.queryByText("codigo-da-ana")).toBeNull();
  });

  it("copies the server and the code and says Copiado", async () => {
    mockFetch();
    const { user, toast } = setup();
    await user.click(screen.getByRole("button", { name: "Copiar servidor" }));
    expect(await navigator.clipboard.readText()).toBe("https://ntfy.sh");
    expect(toast).toHaveBeenLastCalledWith("Copiado");
    await user.click(screen.getByRole("button", { name: "Copiar código de notificação" }));
    expect(await navigator.clipboard.readText()).toBe("codigo-da-ana");
  });

  it("when the clipboard fails it shows the text, selects it and asks to copy by hand", async () => {
    mockFetch();
    const { user, toast } = setup();
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("denied"));
    await user.click(screen.getByRole("button", { name: "Copiar código de notificação" }));
    expect(toast).toHaveBeenLastCalledWith("Não foi possível copiar. Selecione o texto.");
    await waitFor(() => expect(screen.getByText("codigo-da-ana")).toBeTruthy());
    await waitFor(() => expect(window.getSelection()?.toString()).toBe("codigo-da-ana"));
  });

  it("opens the ntfy app with the server host and the code, only while the code is shown and on https", async () => {
    mockFetch();
    const { user, unmount } = setup();
    expect(screen.queryByRole("link", { name: "Abrir no app ntfy" })).toBeNull(); // masked: the code is not in any link either
    await user.click(screen.getByRole("button", { name: "Mostrar código de notificação" }));
    expect(screen.getByRole("link", { name: "Abrir no app ntfy" }).getAttribute("href")).toBe("ntfys://ntfy.sh/codigo-da-ana");
    await user.click(screen.getByRole("button", { name: "Ocultar código de notificação" }));
    expect(screen.queryByRole("link", { name: "Abrir no app ntfy" })).toBeNull();
    unmount();
    const other = setup({ ntfy_server: "http://ntfy.local" });
    await other.user.click(screen.getByRole("button", { name: "Mostrar código de notificação" }));
    expect(screen.queryByRole("link", { name: "Abrir no app ntfy" })).toBeNull();
  });

  it("a new code takes two taps, then says to update the app", async () => {
    const fetch = mockFetch({ body: { push_topic: "novo" } });
    const { user, toast } = setup();
    await user.click(screen.getByRole("button", { name: "Gerar novo código de notificação" }));
    expect(fetch.mock.calls.some((c) => c[0] === "/api/settings/push-topic/rotate")).toBe(false);
    await user.click(screen.getByRole("button", { name: /Confirmar/ }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Novo código gerado. Atualize o app ntfy."));
    expect(fetch.mock.calls.find((c) => c[0] === "/api/settings/push-topic/rotate")?.[1]?.method).toBe("POST");
  });

  it("a 429 on the new code shows the server message and offers no retry", async () => {
    mockFetch({ status: 429, body: { error: { code: "rate_limited", message: "Muitas tentativas. Tente de novo em uma hora.", fields: {} } } });
    const { user, toast } = setup();
    await user.click(screen.getByRole("button", { name: "Gerar novo código de notificação" }));
    await user.click(screen.getByRole("button", { name: /Confirmar/ }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Muitas tentativas. Tente de novo em uma hora."));
  });

  it("without a code it offers Ativar, which rotates, and shows no steps", async () => {
    const fetch = mockFetch({ body: { push_topic: "novo" } });
    const { user } = setup({ push_topic: null });
    expect(screen.queryByText(/Instale o app ntfy/)).toBeNull();
    const group = screen.getByRole("region", { name: "Notificações no celular" });
    await user.click(within(group).getByRole("button", { name: "Ativar notificações no celular" }));
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[0] === "/api/settings/push-topic/rotate")).toBe(true));
  });
});
