import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Settings } from "../../api/types";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { DigestSettings } from "./DigestSettings";

const s: Settings = { digest_enabled: true, digest_hour: 20, digest_to: "", account_email: "ana@example.com", push_topic: "x", ntfy_server: "https://ntfy.sh", review_calls_today: 0, review_daily_cap: 60, ntfy_configured: true, digest_configured: true };

function setup(over: Partial<Settings> = {}) {
  const r = renderApp(<DigestSettings s={{ ...s, ...over }} />);
  return { ...r, user: userEvent.setup() };
}

describe("DigestSettings", () => {
  it("shows the account e-mail as the placeholder and says what empty means", () => {
    mockFetch();
    setup();
    const input = screen.getByLabelText("E-mail do resumo") as HTMLInputElement;
    expect(input.value).toBe("");
    expect(input.placeholder).toBe("ana@example.com");
    expect(screen.getByText("Vazio = usa o e-mail da conta")).toBeTruthy();
    expect(input.getAttribute("aria-describedby")).toContain(screen.getByText("Vazio = usa o e-mail da conta").id);
  });

  it("saves on blur only when changed, and says so", async () => {
    const fetch = mockFetch({ body: {} });
    const { user, toast } = setup();
    const input = screen.getByLabelText("E-mail do resumo");
    await user.click(input);
    await user.tab();
    expect(fetch.mock.calls.some((c) => c[1]?.method === "PUT")).toBe(false);
    await user.type(input, "outra@example.com");
    await user.tab();
    await waitFor(() => expect(toast).toHaveBeenCalledWith("E-mail do resumo salvo"));
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(bodyOf(fetch, put)).toEqual({ digest_to: "outra@example.com" });
  });

  it("clearing a saved address sends an empty string", async () => {
    const fetch = mockFetch({ body: {} });
    const { user } = setup({ digest_to: "outra@example.com" });
    await user.clear(screen.getByLabelText("E-mail do resumo"));
    await user.tab();
    await waitFor(() => expect(fetch.mock.calls.some((c) => c[1]?.method === "PUT")).toBe(true));
    expect(bodyOf(fetch, fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT"))).toEqual({ digest_to: "" });
  });

  it("tells the server's reason under the field when the address is refused", async () => {
    mockFetch({ status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { digest_to: "Informe um e-mail válido." } } } });
    const { user } = setup();
    const input = screen.getByLabelText("E-mail do resumo");
    await user.type(input, "isso-nao");
    await user.tab();
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Informe um e-mail válido.");
    expect(input.getAttribute("aria-describedby")).toContain(alert.id);
    expect(input.getAttribute("aria-invalid")).toBe("true");
  });
});
