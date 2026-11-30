import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { ChipsInput } from "./ChipsInput";

function Harness({ start = ["rtx"] }: { start?: string[] }) {
  const [terms, setTerms] = useState(start);
  return <ChipsInput label="Deve conter" terms={terms} onChange={setTerms} />;
}

describe("ChipsInput", () => {
  it("shows each term as a chip that can be removed", async () => {
    const user = userEvent.setup();
    render(<Harness start={["rtx", "4070"]} />);
    await user.click(screen.getByRole("button", { name: "Remover rtx" }));
    expect(screen.queryByRole("button", { name: "Remover rtx" })).toBeNull();
    expect(screen.getByRole("button", { name: "Remover 4070" })).toBeTruthy();
  });

  it("Enter adds what was typed and clears the field", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const input = screen.getByLabelText("Deve conter") as HTMLInputElement;
    await user.type(input, "super{Enter}");
    expect(screen.getByRole("button", { name: "Remover super" })).toBeTruthy();
    expect(input.value).toBe("");
  });

  it("a comma also ends a term, and a term already there is not added twice", async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await user.type(screen.getByLabelText("Deve conter"), "RTX,ti,");
    expect(screen.getAllByRole("button", { name: /^Remover/ }).map((b) => b.getAttribute("aria-label"))).toEqual(["Remover rtx", "Remover ti"]);
  });

  it("leaving the field keeps what was typed", async () => {
    const user = userEvent.setup();
    render(<><Harness /><button type="button">fora</button></>);
    await user.type(screen.getByLabelText("Deve conter"), "super");
    await user.click(screen.getByRole("button", { name: "fora" }));
    expect(screen.getByRole("button", { name: "Remover super" })).toBeTruthy();
  });

  it("Backspace in an empty field removes the last term", async () => {
    const user = userEvent.setup();
    render(<Harness start={["a1", "b2"]} />);
    await user.click(screen.getByLabelText("Deve conter"));
    await user.keyboard("{Backspace}");
    expect(screen.queryByRole("button", { name: "Remover b2" })).toBeNull();
    expect(screen.getByRole("button", { name: "Remover a1" })).toBeTruthy();
  });
});
