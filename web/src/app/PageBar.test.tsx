import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { renderApp } from "../test/fixtures";
import { PageBar } from "./PageBar";

describe("PageBar", () => {
  it("shows the app name and the user's initial, which links to Ajustes", () => {
    renderApp(<PageBar />);
    expect(screen.getByText("ofertas")).toBeTruthy();
    const avatar = screen.getByRole("link", { name: "Ajustes" });
    expect(avatar.textContent).toBe("A");
    expect(avatar.getAttribute("href")).toBe("/ajustes");
  });
});
