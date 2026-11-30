import { Sheet } from "../../ui/Sheet";

/** The "Novo tópico" sheet. A placeholder for now: the form arrives with the Tópicos screen. */
export function NewTopicSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Sheet open={open} onClose={onClose} label="Novo tópico">
      <div className="sheet-head">
        <h2 className="sheet-title">Novo tópico</h2>
        <button type="button" className="icon-btn" onClick={onClose} aria-label="Fechar">✕</button>
      </div>
      <p className="muted lead">Em breve você poderá criar tópicos aqui.</p>
    </Sheet>
  );
}
