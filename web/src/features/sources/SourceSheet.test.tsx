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
  it("adds a Telegram channel by its handle, without the @", async () => {
    const { fetch, onClose, toast, user } = setup("new");
    const dialog = screen.getByRole("dialog", { name: "Canal do Telegram" });
    await user.type(within(dialog).getByLabelText("@ do canal"), "@achadosdotb");
    await user.click(within(dialog).getByRole("button", { name: "Adicionar" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/sources");
    expect(fetch.mock.calls[0][1]?.method).toBe("POST");
    expect(bodyOf(fetch)).toEqual({ handle: "achadosdotb" });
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

  it("tells a duplicate channel apart", async () => {
    const { user } = setup("new", { status: 409, body: { error: { code: "conflict", message: "Esse canal já está na lista.", fields: {} } } });
    await user.type(screen.getByLabelText("@ do canal"), "vrlofertas");
    await user.click(screen.getByRole("button", { name: "Adicionar" }));
    expect(await screen.findByText("Esse canal já está na lista.")).toBeTruthy();
  });

  it("asks for the handle before calling the server", async () => {
    const { fetch, user } = setup("new");
    await user.click(screen.getByRole("button", { name: "Adicionar" }));
    expect(screen.getByText("Informe o @ do canal.")).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });
});

describe("SourceSheet, existing channel", () => {
  it("shows the channel and deleting takes two steps, with Desfazer adding it back", async () => {
    const { fetch, onClose, toast, user } = setup(vrl, { status: 204 });
    expect(screen.getByText("@vrlofertas")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Excluir fonte" }));
    expect(fetch).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Confirmar exclusão" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/sources/3");
    expect(fetch.mock.calls[0][1]?.method).toBe("DELETE");
    const [message, opts] = toast.mock.calls.at(-1)!;
    expect(message).toBe("Fonte excluída");
    opts.action.run();
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
    expect(fetch.mock.calls[1][0]).toBe("/api/sources");
    expect(bodyOf(fetch, 1)).toEqual({ handle: "vrlofertas" });
  });
});
