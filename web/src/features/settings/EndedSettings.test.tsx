import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Settings } from "../../api/types";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { EndedSettings } from "./EndedSettings";

const s: Settings = { digest_enabled: true, digest_hour: 20, digest_to: "", account_email: "ana@example.com", push_topic: "x", ntfy_server: "https://ntfy.sh", review_calls_today: 0, review_daily_cap: 60, digest_configured: true, ended_ttl_days: 3 };

function setup(over: Partial<Settings> = {}) {
  const r = renderApp(<EndedSettings s={{ ...s, ...over }} />);
  return { ...r, user: userEvent.setup() };
}

describe("EndedSettings", () => {
  it("shows the saved limit, the choices and what the row does", () => {
    mockFetch();
    setup();
    const select = screen.getByLabelText("Ofertas encerradas") as HTMLSelectElement;
    expect(select.value).toBe("3");
    expect(Array.from(select.options).map((o) => o.textContent)).toEqual(["1 dia", "3 dias", "7 dias", "15 dias", "30 dias", "Nunca esconder"]);
    expect(Array.from(select.options).map((o) => o.value)).toEqual(["1", "3", "7", "15", "30", "0"]);
    const sub = screen.getByText("Por quanto tempo uma oferta encerrada fica na sua lista.");
    expect(select.getAttribute("aria-describedby")).toContain(sub.id);
  });

  it("shows Nunca esconder for a limit of 0", () => {
    mockFetch();
    setup({ ended_ttl_days: 0 });
    expect((screen.getByLabelText("Ofertas encerradas") as HTMLSelectElement).value).toBe("0");
  });

  it("saves the chosen limit and says so", async () => {
    const fetch = mockFetch({ body: {} });
    const { user, toast } = setup();
    await user.selectOptions(screen.getByLabelText("Ofertas encerradas"), "Nunca esconder");
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Ofertas encerradas salvo"));
    const put = fetch.mock.calls.findIndex((c) => c[1]?.method === "PUT");
    expect(fetch.mock.calls[put][0]).toBe("/api/settings");
    expect(bodyOf(fetch, put)).toEqual({ ended_ttl_days: 0 });
  });

  it("tells the server's reason when the limit is refused", async () => {
    mockFetch({ status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { ended_ttl_days: "Escolha entre 0 e 30 dias." } } } });
    const { user } = setup();
    const select = screen.getByLabelText("Ofertas encerradas");
    await user.selectOptions(select, "7 dias");
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Escolha entre 0 e 30 dias.");
    expect(select.getAttribute("aria-invalid")).toBe("true");
    expect(select.getAttribute("aria-describedby")).toContain(alert.id);
  });
});
