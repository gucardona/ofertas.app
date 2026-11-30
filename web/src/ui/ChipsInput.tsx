import { useState } from "react";
import { Icon } from "./Icon";

/** A list of short terms: each one a chip with a remove button, and a field that adds one on Enter, comma or when it loses focus. */
export function ChipsInput({ id, label, terms, onChange, invalid, describedBy, autoFocus }: {
  id?: string;
  label: string;
  terms: string[];
  onChange: (terms: string[]) => void;
  invalid?: boolean;
  describedBy?: string;
  autoFocus?: boolean;
}) {
  const [text, setText] = useState("");

  function commit(raw: string) {
    const parts = raw.split(",").map((t) => t.trim().replace(/\s+/g, " ")).filter(Boolean);
    const next = [...terms];
    for (const p of parts) if (!next.some((t) => t.toLowerCase() === p.toLowerCase())) next.push(p);
    if (next.length !== terms.length) onChange(next);
    setText("");
  }

  return (
    <div className="chips-input">
      {terms.length > 0 && (
        <ul className="chips-list">
          {terms.map((t) => (
            <li key={t}>
              <button type="button" className="chip term" aria-label={`Remover ${t}`} onClick={() => onChange(terms.filter((x) => x !== t))}>
                {t} <Icon name="close" />
              </button>
            </li>
          ))}
        </ul>
      )}
      <input
        id={id} className="chips-field" aria-label={label} aria-invalid={invalid || undefined} aria-describedby={describedBy}
        placeholder="Adicionar" autoCapitalize="none" autoComplete="off" data-autofocus={autoFocus || undefined} value={text}
        onChange={(e) => (e.target.value.includes(",") ? commit(e.target.value) : setText(e.target.value))}
        onBlur={() => text.trim() && commit(text)}
        onKeyDown={(e) => {
          if (e.key === "Enter") { e.preventDefault(); commit(text); }
          else if (e.key === "Backspace" && text === "" && terms.length > 0) onChange(terms.slice(0, -1));
        }}
      />
    </div>
  );
}
