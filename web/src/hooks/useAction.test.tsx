import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ApiError } from "../api/client";
import { ToastContext } from "../ui/Toast";
import { errorMessage, useAction, useUndo } from "./useAction";

function setup() {
  const qc = new QueryClient();
  const invalidate = vi.spyOn(qc, "invalidateQueries").mockResolvedValue();
  const toast = vi.fn();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>
      <ToastContext.Provider value={{ toast, current: null, dismiss: vi.fn(), pause: vi.fn() }}>{children}</ToastContext.Provider>
    </QueryClientProvider>
  );
  return { wrapper, invalidate, toast };
}

describe("errorMessage", () => {
  it("prefers the first field error, then the API message, and says offline for anything else", () => {
    expect(errorMessage(new ApiError(400, "validation", "Dados inválidos", { name: "obrigatório" }))).toBe("obrigatório");
    expect(errorMessage(new ApiError(409, "conflict", "E-mail já cadastrado"))).toBe("E-mail já cadastrado");
    expect(errorMessage(new TypeError("Failed to fetch"))).toBe("Sem conexão. Tente de novo.");
  });
});

describe("useAction", () => {
  it("a successful run refreshes the data, says the done message and reports success", async () => {
    const { wrapper, invalidate, toast } = setup();
    const { result } = renderHook(() => useAction(), { wrapper });
    let ok = false;
    await act(async () => { ok = await result.current.run(async () => undefined, "Salvo"); });
    expect(ok).toBe(true);
    expect(toast).toHaveBeenCalledWith("Salvo");
    expect(invalidate.mock.calls.map(([f]) => f?.queryKey?.[0]).sort()).toEqual(["data", "me"]);
    expect(result.current.busy).toBe(false);
    expect(result.current.error).toBe("");
  });

  it("a failed run keeps the error, refreshes nothing and says nothing", async () => {
    const { wrapper, invalidate, toast } = setup();
    const { result } = renderHook(() => useAction(), { wrapper });
    let ok = true;
    await act(async () => { ok = await result.current.run(async () => { throw new ApiError(400, "validation", "Dados inválidos", { name: "obrigatório" }); }, "Salvo"); });
    expect(ok).toBe(false);
    expect(result.current.error).toBe("obrigatório");
    expect(invalidate).not.toHaveBeenCalled();
    expect(toast).not.toHaveBeenCalled();
  });
});

describe("useUndo", () => {
  it("Desfazer runs the recreate call and refreshes; a failure is told in a toast", async () => {
    const { wrapper, invalidate, toast } = setup();
    const { result } = renderHook(() => useUndo(), { wrapper });
    const ok = result.current(async () => undefined);
    expect(ok.label).toBe("Desfazer");
    ok.run();
    await waitFor(() => expect(invalidate).toHaveBeenCalled());
    const failing = result.current(async () => { throw new Error("offline"); });
    failing.run();
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Sem conexão. Tente de novo."));
  });
});
