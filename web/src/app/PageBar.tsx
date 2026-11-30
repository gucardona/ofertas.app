import { Link } from "react-router";
import { useApp } from "./context";

/** Top of the screens on a phone: the app name and the avatar. */
export function PageBar() {
  const { user } = useApp();
  return (
    <div className="bar">
      <div className="wallet"><strong className="wallet-name">ofertas</strong></div>
      <Link className="avatar" to="/ajustes" aria-label="Ajustes">{user.name[0]?.toUpperCase()}</Link>
    </div>
  );
}
