import { PageBar } from "../app/PageBar";
import { useApp } from "../app/context";

/** The topics. A placeholder until the topics API exists. */
export function Topicos() {
  const { openNewTopic } = useApp();
  return (
    <>
      <PageBar />
      <h1 className="page-title">Tópicos</h1>
      <div className="empty">
        <p>Nenhum tópico ainda. Um tópico diz o que você quer encontrar.</p>
        <button type="button" className="btn" onClick={openNewTopic}>Novo tópico</button>
      </div>
    </>
  );
}
