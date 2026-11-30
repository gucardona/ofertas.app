import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";

/** The matched deals. A placeholder until the deals API exists: it shows the empty state of a person with no topics. */
export function Ofertas() {
  const { openNewTopic } = useApp();
  return (
    <>
      <PageBar />
      <h1 className="page-title">Ofertas</h1>
      <div className="empty">
        <p>Crie um tópico e o app avisa quando aparecer uma oferta.</p>
        <button type="button" className="btn" onClick={openNewTopic}>Novo tópico</button>
      </div>
    </>
  );
}
