import { screen, waitFor, within } from "@testing-library/react";
import { vi } from "vitest";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Topic } from "../api/types";
import { appCtx, mockFetch, renderApp } from "../test/fixtures";
import { Topicos } from "./Topicos";

const gpu: Topic = { id: 7, name: "Placa de vídeo", path: "Informática / Placas", max_price_cents: 600000, min_price_cents: null, urgent: true, paused: false, all: ["rtx"], any: [], none: [] };
const ps5: Topic = { id: 9, name: "PS5", path: "", max_price_cents: 400000, min_price_cents: 200000, urgent: true, paused: false, all: ["ps5"], any: [], none: [] };
const book: Topic = { id: 8, name: "Livros de Go", path: "", max_price_cents: null, min_price_cents: null, urgent: false, paused: true, all: ["go"], any: [], none: [] };

const withTopics = (topics: Topic[]) => mockFetch((url) => (url === "/api/topics" ? { body: { topics } } : {}));

describe("Topicos", () => {
  it("lists each topic with its path and a one-line summary", async () => {
    withTopics([gpu, book]);
    renderApp(<Topicos />);
    const row = await screen.findByRole("button", { name: /Placa de vídeo/ });
    expect(row.textContent).toContain("Informática / Placas");
    expect(row.textContent).toContain("Avisa na hora · até R$ 6.000");
    expect(screen.getByRole("button", { name: /Livros de Go/ }).textContent).toContain("Só no resumo");
  });

  it("shows the minimum with the ceiling, or alone", async () => {
    const floorOnly: Topic = { ...book, id: 10, name: "Consoles", paused: false, urgent: true, max_price_cents: null, min_price_cents: 150000 };
    withTopics([ps5, floorOnly]);
    renderApp(<Topicos />);
    expect((await screen.findByRole("button", { name: /PS5/ })).textContent).toContain("Avisa na hora · de R$ 2.000 até R$ 4.000");
    expect(screen.getByRole("button", { name: /Consoles/ }).textContent).toContain("Avisa na hora · a partir de R$ 1.500");
  });

  it("dims a paused topic and says so", async () => {
    withTopics([gpu, book]);
    renderApp(<Topicos />);
    const paused = await screen.findByRole("button", { name: /Livros de Go/ });
    expect(paused.textContent).toContain("Pausado");
    expect(paused.className).toContain("dim");
    expect(screen.getByRole("button", { name: /Placa de vídeo/ }).className).not.toContain("dim");
  });

  it("opens the topic's sheet when a row is tapped", async () => {
    withTopics([gpu]);
    const user = userEvent.setup();
    renderApp(<Topicos />);
    await user.click(await screen.findByRole("button", { name: /Placa de vídeo/ }));
    const sheet = await screen.findByRole("dialog", { name: "Editar tópico" });
    expect((within(sheet).getByLabelText("Nome") as HTMLInputElement).value).toBe("Placa de vídeo");
  });

  it("without topics it invites to create one and the button opens the creation sheet", async () => {
    withTopics([]);
    const openNewTopic = vi.fn();
    const user = userEvent.setup();
    renderApp(<Topicos />, appCtx({ openNewTopic }));
    expect(await screen.findByText(/Nenhum tópico ainda/)).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Novo tópico" }));
    expect(openNewTopic).toHaveBeenCalled();
  });

  it("shows a loading bar before the answer and a retry when it fails", async () => {
    mockFetch({ status: 500, body: { error: { code: "internal", message: "Erro interno" } } });
    const { container } = renderApp(<Topicos />);
    expect(container.querySelector(".skeleton")).toBeTruthy();
    await waitFor(() => expect(screen.getByRole("button", { name: "Tentar de novo" })).toBeTruthy());
  });
});
