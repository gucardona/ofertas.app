import { NavLink } from "react-router";
import { Icon } from "../ui/Icon";
import { NAV_ITEMS } from "./nav";

/** Phone navigation: a floating bar with the destinations and, apart from it, the + button. */
export function TabBar({ onAdd }: { onAdd: () => void }) {
  return (
    <nav className="tabbar" aria-label="Navegação">
      <div className="tabbar-pill">
        {NAV_ITEMS.map((item) => (
          <NavLink key={item.to} to={item.to} end={item.end}>
            <Icon name={item.icon} />
            <span className="tab-label">{item.label}</span>
          </NavLink>
        ))}
      </div>
      <button type="button" className="fab" onClick={onAdd} aria-label="Novo tópico">
        <Icon name="plus" />
      </button>
    </nav>
  );
}
