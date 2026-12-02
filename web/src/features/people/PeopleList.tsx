import { api } from "../../api/client";
import { usePeople } from "../../api/queries";
import type { Person } from "../../api/types";
import { useApp } from "../../app/context";
import { useAction } from "../../hooks/useAction";
import { ConfirmButton } from "../../ui/ConfirmButton";

/** One person: name and e-mail, the "administrador" tag, "Você" on the caller's own row, and Remover for everyone else who is not an administrator. */
function PersonRow({ person: p, isSelf, busy, onRemove }: { person: Person; isSelf: boolean; busy: boolean; onRemove: () => void }) {
  return (
    <li className="list-row">
      <span className="lr-label">
        <span className="desc">{p.name}</span>
        <span className="meta">{p.email}</span>
      </span>
      {p.is_admin && <span className="meta">administrador</span>}
      {isSelf && <span className="meta">Você</span>}
      {!isSelf && !p.is_admin && (
        <ConfirmButton
          className="chip" confirmClassName="chip danger" label="Remover" confirmLabel="Confirmar remoção"
          ariaLabel={`Remover ${p.name}`} confirmAriaLabel={`Confirmar remoção de ${p.name}`} disabled={busy} onConfirm={onRemove}
        />
      )}
    </li>
  );
}

/** The people with an account, for the administrator: removing one deletes their topics and history too. */
export function PeopleList() {
  const people = usePeople();
  const { user } = useApp();
  const { run, busy, error } = useAction();

  if (people.error) {
    return (
      <div className="empty">
        <p>Não foi possível carregar as pessoas.</p>
        <button type="button" className="btn" onClick={() => void people.refetch()}>Tentar de novo</button>
      </div>
    );
  }
  if (!people.data) return <div className="skeleton" role="status" aria-label="Carregando pessoas" />;
  if (people.data.length === 0) return <p className="meta">Nenhuma pessoa por aqui.</p>;
  return (
    <>
      <ul className="list-group people">
        {people.data.map((p) => (
          <PersonRow key={p.id} person={p} isSelf={p.id === user.id} busy={busy} onRemove={() => void run(() => api.del(`/users/${p.id}`), "Pessoa removida")} />
        ))}
      </ul>
      <p className="meta">Remove também os tópicos e o histórico. Não dá para desfazer.</p>
      {error && <p className="error" role="alert">{error}</p>}
    </>
  );
}
