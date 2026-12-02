import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Person } from "../../api/types";
import { appCtx, mockFetch, renderApp } from "../../test/fixtures";
import { PeopleList } from "./PeopleList";

const ana: Person = { id: 1, name: "Ana Souza", email: "ana@example.com", is_admin: true, created_at: "2026-11-30T10:00:00Z" };
const bia: Person = { id: 2, name: "Bia", email: "bia@example.com", is_admin: false, created_at: "2026-12-01T10:00:00Z" };
const caio: Person = { id: 3, name: "Caio", email: "caio@example.com", is_admin: false, created_at: "2026-12-02T10:00:00Z" };

/** Serves `people` on GET /api/users and `reply` on everything else; a removal takes the person out of later lists. */
function serve(people: Person[], reply: { status?: number; body?: unknown } = { status: 204 }) {
  let current = people;
  return mockFetch((url, init) => {
    if (url === "/api/users" && init.method === "GET") return { body: { users: current } };
    if (init.method === "DELETE") {
      if ((reply.status ?? 204) === 204) current = current.filter((p) => `/api/users/${p.id}` !== url);
      return reply;
    }
    return {};
  });
}

/** The list item of the person called `name`. */
const rowOf = (name: string) => screen.getAllByRole("listitem").find((li) => within(li).queryByText(name))!;

function setup() {
  const r = renderApp(<PeopleList />, appCtx({ isAdmin: true }));
  return { ...r, user: userEvent.setup() };
}

describe("PeopleList", () => {
  it("shows a loading state, then each person with name and e-mail", async () => {
    serve([ana, bia]);
    setup();
    expect(screen.getByRole("status", { name: "Carregando pessoas" })).toBeTruthy();
    expect(await screen.findByText("Bia")).toBeTruthy();
    expect(screen.getByText("bia@example.com")).toBeTruthy();
    expect(screen.getByText("ana@example.com")).toBeTruthy();
  });

  it("tags the administrator and the caller, and offers Remover only for the others", async () => {
    serve([ana, bia, caio]);
    setup();
    await screen.findByText("Bia");
    const anaRow = rowOf("Ana Souza");
    expect(within(anaRow).getByText("administrador")).toBeTruthy();
    expect(within(anaRow).getByText("Você")).toBeTruthy();
    expect(within(anaRow).queryByRole("button")).toBeNull();
    const biaRow = rowOf("Bia");
    expect(within(biaRow).queryByText("administrador")).toBeNull();
    expect(within(biaRow).queryByText("Você")).toBeNull();
    expect(screen.getAllByRole("button", { name: /^Remover / }).map((b) => b.getAttribute("aria-label"))).toEqual(["Remover Bia", "Remover Caio"]);
  });

  it("does not offer Remover for another administrator", async () => {
    serve([ana, { ...bia, is_admin: true }]);
    setup();
    await screen.findByText("Bia");
    expect(screen.queryByRole("button", { name: /^Remover / })).toBeNull();
  });

  it("says what removing does, in the words of the design", async () => {
    serve([ana, bia]);
    setup();
    expect(await screen.findByText("Remove também os tópicos e o histórico. Não dá para desfazer.")).toBeTruthy();
  });

  it("removes only after a second click, then says so and drops the row", async () => {
    const fetch = serve([ana, bia, caio]);
    const { user, toast } = setup();
    await user.click(await screen.findByRole("button", { name: "Remover Bia" }));
    expect(fetch.mock.calls.some((c) => c[1]?.method === "DELETE")).toBe(false);
    await user.click(screen.getByRole("button", { name: "Confirmar remoção de Bia" }));
    await waitFor(() => expect(toast).toHaveBeenCalledWith("Pessoa removida"));
    const del = fetch.mock.calls.find((c) => c[1]?.method === "DELETE")!;
    expect(del[0]).toBe("/api/users/2");
    await waitFor(() => expect(screen.queryByText("Bia")).toBeNull());
    expect(screen.getByText("Caio")).toBeTruthy();
  });

  it("tells the server's reason when the removal is refused, and keeps the row", async () => {
    serve([ana, bia], { status: 409, body: { error: { code: "conflict", message: "Não dá para remover um administrador." } } });
    const { user, toast } = setup();
    await user.click(await screen.findByRole("button", { name: "Remover Bia" }));
    await user.click(screen.getByRole("button", { name: "Confirmar remoção de Bia" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Não dá para remover um administrador.");
    expect(toast).not.toHaveBeenCalled();
    expect(screen.getByText("Bia")).toBeTruthy();
  });

  it("says when there is nobody", async () => {
    serve([]);
    setup();
    expect(await screen.findByText("Nenhuma pessoa por aqui.")).toBeTruthy();
  });

  it("says when the list cannot be loaded, and tries again", async () => {
    let fail = true;
    mockFetch(() => (fail ? { status: 500, body: { error: { code: "error", message: "x" } } } : { body: { users: [ana] } }));
    const { user } = setup();
    expect(await screen.findByText("Não foi possível carregar as pessoas.")).toBeTruthy();
    fail = false;
    await user.click(screen.getByRole("button", { name: "Tentar de novo" }));
    expect(await screen.findByText("ana@example.com")).toBeTruthy();
  });
});
