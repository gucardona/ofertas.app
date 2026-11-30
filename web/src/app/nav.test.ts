import { describe, expect, it } from "vitest";
import { NAV_ITEMS } from "./nav";

describe("NAV_ITEMS", () => {
  it("lists Ofertas, Tópicos and Fontes, in that order", () => {
    expect(NAV_ITEMS.map((i) => [i.label, i.to])).toEqual([["Ofertas", "/"], ["Tópicos", "/topicos"], ["Fontes", "/fontes"]]);
  });

  it("only the home matches exactly, so it is not marked on every screen", () => {
    expect(NAV_ITEMS.filter((i) => i.end).map((i) => i.to)).toEqual(["/"]);
  });

  it("never links to Ajustes: it is reached through the avatar", () => {
    expect(NAV_ITEMS.map((i) => i.to)).not.toContain("/ajustes");
  });
});
