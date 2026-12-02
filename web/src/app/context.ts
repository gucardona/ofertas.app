import { createContext, useContext } from "react";
import type { User } from "../api/types";

/** What every screen inside the Shell can read: who is signed in and how to open the "Novo tópico" sheet. */
export interface AppCtx {
  user: User;
  /** Whether the signed-in person is an administrator, who sees the Administração group of Ajustes. */
  isAdmin: boolean;
  /** Opens the "Novo tópico" sheet. */
  openNewTopic: () => void;
}

export const Ctx = createContext<AppCtx | null>(null);

export function useApp() {
  const c = useContext(Ctx);
  if (!c) throw new Error("useApp used outside the Shell");
  return c;
}

export const firstName = (full: string) => full.split(" ")[0];
