import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { OptionList, PickerView } from "./pickers";

describe("PickerView", () => {
  it("shows its title and goes back", async () => {
    const onBack = vi.fn();
    render(<PickerView title="Categoria" onBack={onBack}><p>conteúdo</p></PickerView>);
    expect(screen.getByRole("heading", { name: "Categoria" })).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Voltar" }));
    expect(onBack).toHaveBeenCalledTimes(1);
  });
});

describe("OptionList", () => {
  it("marks the chosen option and reports typed values (numbers and strings)", async () => {
    const onPick = vi.fn();
    const { unmount } = render(<OptionList options={[{ value: 1, label: "Aviso" }, { value: 2, label: "Resumo" }]} value={2} onPick={onPick} />);
    expect(screen.getByRole("button", { name: "Resumo" }).getAttribute("aria-pressed")).toBe("true");
    await userEvent.click(screen.getByRole("button", { name: "Aviso" }));
    expect(onPick).toHaveBeenLastCalledWith(1);
    unmount();
    render(<OptionList options={[{ value: "a", label: "Ana" }]} value={null} onPick={onPick} />);
    await userEvent.click(screen.getByRole("button", { name: "Ana" }));
    expect(onPick).toHaveBeenLastCalledWith("a");
  });
});
