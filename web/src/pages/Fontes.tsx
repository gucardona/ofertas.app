import { PageBar } from "../app/PageBar";

/** The deal sources. A placeholder until the sources API exists. */
export function Fontes() {
  return (
    <>
      <PageBar />
      <h1 className="page-title">Fontes</h1>
      <div className="empty">
        <p>As fontes de ofertas aparecem aqui.</p>
      </div>
    </>
  );
}
