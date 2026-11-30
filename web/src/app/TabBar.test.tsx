import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { appCtx, renderApp } from "../test/fixtures";
import { TabBar } from "./TabBar";

const nav = () => screen.getByRole("navigation", { name: "Navegação" });
const labels = () => within(nav()).getAllByRole("link").map((a) => a.textContent);

describe("TabBar", () => {
  it("links the destinations in order", () => {
    renderApp(<TabBar onAdd={vi.fn()} />);
    expect(labels()).toEqual(["Ofertas", "Tópicos", "Fontes"]);
    expect(within(nav()).getByRole("link", { name: "Tópicos" }).getAttribute("href")).toBe("/topicos");
  });

  it("the + button opens Novo tópico", async () => {
    const onAdd = vi.fn();
    renderApp(<TabBar onAdd={onAdd} />);
    await userEvent.click(screen.getByRole("button", { name: "Novo tópico" }));
    expect(onAdd).toHaveBeenCalledTimes(1);
  });

  it("marks only the current destination", () => {
    renderApp(<TabBar onAdd={vi.fn()} />, appCtx(), "/fontes");
    const current = within(nav()).getAllByRole("link").filter((a) => a.getAttribute("aria-current") === "page");
    expect(current.map((a) => a.getAttribute("href"))).toEqual(["/fontes"]);
  });
});
