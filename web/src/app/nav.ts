import type { IconName } from "../ui/Icon";

export interface NavItem {
  to: string;
  label: string;
  icon: IconName;
  end?: boolean;
}

/** The destinations of the app. Ajustes is reached through the avatar. */
export const NAV_ITEMS: NavItem[] = [
  { to: "/", label: "Ofertas", icon: "home", end: true },
  { to: "/topicos", label: "Tópicos", icon: "list" },
  { to: "/fontes", label: "Fontes", icon: "tray" },
];
