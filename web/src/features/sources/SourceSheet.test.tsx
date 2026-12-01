import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Source } from "../../api/types";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { SourceSheet } from "./SourceSheet";

const vrl: Source = { id: 3, kind: "telegram", name: "VRL Melhores Promoções", handle: "vrlofertas", enabled: true, last_fetch_at: null, last_error: "", deals_30d: 0, exclusive_30d: 0 };

function setup(source: Source | "new", reply: Parameters<typeof mockFetch>[0] = { status: 201, body: {} }) {
  const fetch = mockFetch(reply);
  const onClose = vi.fn();
  const r = renderApp(<SourceSheet source={source} onClose={onClose} />);
  return { fetch, onClose, user: userEvent.setup(), ...r };
}

describe("SourceSheet, new", () => {
  it("sends what the person typed, trimmed, and lets the server read the format", async () => {
    const { fetch, onClose, toast, user } = setup("new");
    const dialog = screen.getByRole("dialog", { name: "Canal do Telegram" });
    await user.type(within(dialog).getByLabelText("@ do canal"), "  https://t.me/s/achadosdotb ");
    await user.click(within(dialog).getByRole("button", { name: "Adicionar" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/sources");
    expect(fetch.mock.calls[0][1]?.method).toBe("POST");
    expect(bodyOf(fetch)).toEqual({ handle: "https://t.me/s/achadosdotb" });
    expect(toast).toHaveBeenCalledWith("Canal adicionado");
  });

  it("shows the server's message under the field when the channel is not found", async () => {
    const { onClose, user } = setup("new", { status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { handle: "Canal não encontrado ou sem prévia pública" } } } });
    await user.type(screen.getByLabelText("@ do canal"), "naoexiste");
    await user.click(screen.getByRole("button", { name: "Adicionar" }));
    const message = await screen.findByText("Canal não encontrado ou sem prévia pública");
    expect(screen.getByLabelText("@ do canal").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByLabelText("@ do canal").getAttribute("aria-describedby")).toBe(message.id);
    expect(onClose).not.toHaveBeenCalled();
  });

  it.each([
    ["a channel already followed", 409, "conflict", "Você já segue este canal."],
    ["15 channels followed", 409, "conflict", "Você já segue 15 canais. Deixe de seguir algum para adicionar outro."],
    ["too many adds in an hour", 429, "rate_limited", "Muitas tentativas, aguarde alguns minutos"],
  ])("shows the server's own words under the field for %s", async (_name, status, code, message) => {
    const { onClose, user } = setup("new", { status, body: { error: { code, message } } });
    await user.type(screen.getByLabelText("@ do canal"), "vrlofertas");
    await user.click(screen.getByRole("button", { name: "Adicionar" }));
    const text = await screen.findByText(message);
    expect(text.id).toBe(screen.getByLabelText("@ do canal").getAttribute("aria-describedby"));
    expect(screen.getByLabelText("@ do canal").getAttribute("aria-invalid")).toBe("true");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("lists what can be added and what cannot", () => {
    setup("new");
    const help = screen.getByRole("group", { name: "O que pode adicionar" });
    for (const format of ["@canal", "canal", "t.me/canal", "https://t.me/canal", "https://t.me/s/canal"]) {
      expect(within(help).getByText(format)).toBeTruthy();
    }
    expect(within(help).getByText(/Canais públicos do Telegram que mostram uma prévia na web/)).toBeTruthy();
    expect(within(help).getByText(/grupos e conversas privadas, links de convite, WhatsApp e sites/)).toBeTruthy();
  });

  it("asks for the handle before calling the server", async () => {
    const { fetch, user } = setup("new");
    await user.click(screen.getByRole("button", { name: "Adicionar" }));
    expect(screen.getByText("Informe o @ do canal.")).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });
});

describe("SourceSheet, existing channel", () => {
  it("shows the channel and unfollowing takes two steps, with Desfazer following it again", async () => {
    const { fetch, onClose, toast, user } = setup(vrl, { status: 204 });
    expect(screen.getByText("@vrlofertas")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Deixar de seguir" }));
    expect(fetch).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Confirmar" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/sources/3");
    expect(fetch.mock.calls[0][1]?.method).toBe("DELETE");
    const [message, opts] = toast.mock.calls.at(-1)!;
    expect(message).toBe("Você deixou de seguir este canal");
    opts.action.run();
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
    expect(fetch.mock.calls[1][0]).toBe("/api/sources");
    expect(bodyOf(fetch, 1)).toEqual({ handle: "vrlofertas" });
  });
});
