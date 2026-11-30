import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Topic } from "../../api/types";
import { bodyOf, mockFetch, renderApp } from "../../test/fixtures";
import { TopicSheet } from "./TopicSheet";

const gpu: Topic = { id: 7, name: "Placa de vídeo", path: "Informática", max_price_cents: 600000, urgent: true, paused: false, all: ["rtx"], any: ["4070", "4060"], none: ["usada"] };

function setup(topic: Topic | "new", reply: Parameters<typeof mockFetch>[0] = { status: 201, body: {} }) {
  const fetch = mockFetch(reply);
  const onClose = vi.fn();
  const r = renderApp(<TopicSheet topic={topic} onClose={onClose} />);
  return { fetch, onClose, user: userEvent.setup(), ...r };
}

describe("TopicSheet, new", () => {
  it("creates a topic with the price in cents and the name words as required terms", async () => {
    const { fetch, onClose, toast, user } = setup("new");
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByLabelText("Nome"), "RTX 4070 Super");
    await user.type(within(dialog).getByLabelText("Preço máximo (R$)"), "6.000");
    await user.click(within(dialog).getByRole("button", { name: "Criar" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/topics");
    expect(fetch.mock.calls[0][1]?.method).toBe("POST");
    expect(bodyOf(fetch)).toEqual({ name: "RTX 4070 Super", path: "", max_price_cents: 600000, urgent: true, paused: false, all: ["RTX", "4070", "Super"], any: [], none: [] });
    expect(toast).toHaveBeenCalledWith("Tópico criado");
  });

  it("shows the proposed words as removable chips under Opções avançadas", async () => {
    const { fetch, user } = setup("new");
    await user.type(screen.getByLabelText("Nome"), "RTX 4070");
    expect(screen.getByRole("button", { name: "Opções avançadas" }).getAttribute("aria-expanded")).toBe("true");
    await user.click(screen.getByRole("button", { name: "Remover 4070" }));
    await user.click(screen.getByRole("button", { name: "Criar" }));
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(bodyOf(fetch).all).toEqual(["RTX"]);
  });

  it("once the required terms were edited, the name no longer changes them", async () => {
    const { fetch, user } = setup("new");
    await user.type(screen.getByLabelText("Nome"), "RTX");
    await user.type(screen.getByLabelText("Deve conter"), "ti{Enter}");
    await user.type(screen.getByLabelText("Nome"), " Super");
    await user.click(screen.getByRole("button", { name: "Criar" }));
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(bodyOf(fetch).all).toEqual(["RTX", "ti"]);
  });

  it("asks for a name before calling the server", async () => {
    const { fetch, user } = setup("new");
    await user.click(screen.getByRole("button", { name: "Criar" }));
    expect(screen.getByText("Dê um nome ao tópico.")).toBeTruthy();
    expect(screen.getByLabelText("Nome").getAttribute("aria-invalid")).toBe("true");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("refuses a price that is not an amount", async () => {
    const { fetch, user } = setup("new");
    await user.type(screen.getByLabelText("Nome"), "Mouse");
    await user.type(screen.getByLabelText("Preço máximo (R$)"), "barato");
    await user.click(screen.getByRole("button", { name: "Criar" }));
    expect(screen.getByText("Use um valor como 6000 ou 6.000,50.")).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });

  it("puts a server field error under its field and keeps the sheet open", async () => {
    const { onClose, user } = setup("new", { status: 400, body: { error: { code: "validation", message: "Dados inválidos", fields: { all: "Informe ao menos um termo em “Deve conter”." } } } });
    await user.type(screen.getByLabelText("Nome"), "Mouse");
    await user.click(screen.getByRole("button", { name: "Criar" }));
    expect(await screen.findByText("Informe ao menos um termo em “Deve conter”.")).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("has no Pausado switch nor delete button", () => {
    setup("new");
    expect(screen.queryByRole("switch", { name: "Pausado" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Excluir tópico" })).toBeNull();
  });

  it("the advanced part stays open on create, and its row uses an icon for the chevron, not a text glyph", () => {
    setup("new");
    const row = screen.getByRole("button", { name: "Opções avançadas" });
    expect(row.getAttribute("aria-expanded")).toBe("true");
    expect(row.textContent).toBe("Opções avançadas");
    expect(row.querySelector("svg")).toBeTruthy();
    expect(screen.getByLabelText("Caminho")).toBeTruthy();
  });

  it("the path field says it only organizes the list", () => {
    setup("new");
    const path = screen.getByLabelText("Caminho") as HTMLInputElement;
    expect(path.placeholder).toBe("Ex.: Eletrônicos / TVs");
    const hint = document.getElementById(path.getAttribute("aria-describedby") ?? "");
    expect(hint?.textContent).toBe("Só para organizar a lista. Não muda o filtro.");
  });

  it("the price field is numeric on a phone keyboard", () => {
    setup("new");
    expect(screen.getByLabelText("Preço máximo (R$)").getAttribute("inputmode")).toBe("numeric");
  });
});

describe("TopicSheet, edit", () => {
  it("fills the fields and replaces the topic with what was changed", async () => {
    const { fetch, onClose, toast, user } = setup(gpu, { body: {} });
    expect((screen.getByLabelText("Nome") as HTMLInputElement).value).toBe("Placa de vídeo");
    expect((screen.getByLabelText("Preço máximo (R$)") as HTMLInputElement).value).toBe("6000");
    await user.click(screen.getByRole("switch", { name: "Pausado" }));
    await user.click(screen.getByRole("button", { name: "Opções avançadas" }));
    expect((screen.getByLabelText("Caminho") as HTMLInputElement).value).toBe("Informática");
    await user.type(screen.getByLabelText("Não pode conter"), "reembalada{Enter}");
    await user.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch.mock.calls[0][0]).toBe("/api/topics/7");
    expect(fetch.mock.calls[0][1]?.method).toBe("PUT");
    expect(bodyOf(fetch)).toEqual({ name: "Placa de vídeo", path: "Informática", max_price_cents: 600000, urgent: true, paused: true, all: ["rtx"], any: ["4070", "4060"], none: ["usada", "reembalada"] });
    expect(toast).toHaveBeenCalledWith("Tópico salvo");
  });

  it("an emptied price means no ceiling", async () => {
    const { fetch, user } = setup(gpu, { body: {} });
    await user.clear(screen.getByLabelText("Preço máximo (R$)"));
    await user.click(screen.getByRole("button", { name: "Salvar" }));
    await waitFor(() => expect(fetch).toHaveBeenCalled());
    expect(bodyOf(fetch).max_price_cents).toBeNull();
  });

  it("deleting takes two steps and says Tópico excluído, with no Desfazer (an undo would re-send the deals already e-mailed)", async () => {
    const { fetch, onClose, toast, user } = setup(gpu, { status: 204 });
    await user.click(screen.getByRole("button", { name: "Excluir tópico" }));
    expect(fetch).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Confirmar exclusão" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch.mock.calls[0][0]).toBe("/api/topics/7");
    expect(fetch.mock.calls[0][1]?.method).toBe("DELETE");
    expect(toast).toHaveBeenLastCalledWith("Tópico excluído");
  });
});
