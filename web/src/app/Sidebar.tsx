import { Link, NavLink } from "react-router";
import { useApp } from "./context";
import { Icon } from "../ui/Icon";
import { NAV_ITEMS } from "./nav";

/** Desktop navigation: the app name on top, destinations, the new-topic button and the profile, which leads to Ajustes. */
export function Sidebar({ onAdd }: { onAdd: () => void }) {
  const { user } = useApp();
  return (
    <aside className="sidebar" aria-label="Barra lateral">
      <div className="wallet"><strong className="wallet-name">ofertas</strong></div>
      <nav aria-label="Navegação">
        {NAV_ITEMS.map((item) => (
          <NavLink key={item.to} to={item.to} end={item.end}>
            <Icon name={item.icon} />
            {item.label}
          </NavLink>
        ))}
      </nav>
      <div className="grow" />
      <button type="button" className="btn add" onClick={onAdd}>
        <Icon name="plus" />
        Novo tópico
      </button>
      <Link className="profile" to="/ajustes" aria-label="Ajustes">
        <span className="avatar">{user.name[0]?.toUpperCase()}</span>
        <span>{user.name}<small>Ajustes</small></span>
      </Link>
    </aside>
  );
}
