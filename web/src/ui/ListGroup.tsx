import type { ReactNode } from "react";
import { Link } from "react-router";

/** A white block of rows, as in system settings lists. */
export function ListGroup({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`list-group ${className}`.trim()}>{children}</div>;
}

/**
 * One row. With `onClick` the whole row is a button (label and value form its name); without it, a plain row that can hold
 * `trailing` controls such as a Switch. With both `onClick` and `trailing`, the label area is the button and the trailing control sits beside it.
 */
export function ListRow({ id, className, label, value, icon, onClick, to, chevron, trailing, disabled }: {
  id?: string;
  className?: string;
  label: ReactNode;
  value?: ReactNode;
  icon?: ReactNode;
  onClick?: () => void;
  /** Makes the row a link to another screen. */
  to?: string;
  chevron?: boolean;
  trailing?: ReactNode;
  disabled?: boolean;
}) {
  const cls = `list-row ${className ?? ""}`.trim();
  const main = (
    <>
      {icon !== undefined && <span className="lr-icon" aria-hidden="true">{icon}</span>}
      <span className="lr-label">{label}</span>
      {value !== undefined && <>{" "}<span className="lr-value">{value}</span></>}
    </>
  );
  const chev = chevron && <span className="lr-chevron" aria-hidden="true">›</span>;
  if (to) return <Link to={to} className={cls}>{main}{trailing}{chev}</Link>;
  if (!onClick) return <div className={cls}>{main}{trailing}{chev}</div>;
  // a button cannot hold another control: with a trailing Switch the row is a div, the label area is the button, the Switch its sibling
  if (trailing) {
    return (
      <div className={`${cls} split`}>
        <button type="button" id={id} className="lr-main" onClick={onClick} disabled={disabled}>{main}{chev}</button>
        {trailing}
      </div>
    );
  }
  return (
    <button type="button" id={id} className={cls} onClick={onClick} disabled={disabled}>
      {main}{chev}
    </button>
  );
}
