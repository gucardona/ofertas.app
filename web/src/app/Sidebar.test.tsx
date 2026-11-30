import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { appCtx, renderApp } from "../test/fixtures";
import { Sidebar } from "./Sidebar";

const nav = () => screen.getByRole("navigation", { name: "Navegação" });
const labels = () => within(nav()).getAllByRole("link").map((a) => a.textContent);

describe("Sidebar", () => {
  it("links the destinations in order", () => {
    renderApp(<Sidebar onAdd={vi.fn()} />);
    expect(labels()).toEqual(["Ofertas", "Tópicos", "Fontes"]);
  });

  it("has no Ajustes among the destinations", () => {
    renderApp(<Sidebar onAdd={vi.fn()} />);
    expect(within(nav()).queryByRole("link", { name: /Ajustes/ })).toBeNull();
  });

  it("marks only the current destination", () => {
    renderApp(<Sidebar onAdd={vi.fn()} />, appCtx(), "/topicos");
    const current = within(nav()).getAllByRole("link").filter((a) => a.getAttribute("aria-current") === "page");
    expect(current.map((a) => a.getAttribute("href"))).toEqual(["/topicos"]);
  });

  it("Novo tópico opens the sheet", async () => {
    const onAdd = vi.fn();
    renderApp(<Sidebar onAdd={onAdd} />);
    await userEvent.click(screen.getByRole("button", { name: "Novo tópico" }));
    expect(onAdd).toHaveBeenCalledTimes(1);
  });

  it("the profile is the one way to Ajustes", () => {
    renderApp(<Sidebar onAdd={vi.fn()} />);
    const profile = screen.getByRole("link", { name: "Ajustes" });
    expect(profile.getAttribute("href")).toBe("/ajustes");
    expect(profile.textContent).toContain("Ana Souza");
  });
});
