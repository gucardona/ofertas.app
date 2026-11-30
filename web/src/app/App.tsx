import { Navigate, Route, Routes } from "react-router";
import { Fontes } from "../pages/Fontes";
import { Login } from "../pages/Login";
import { Ofertas } from "../pages/Ofertas";
import { Settings } from "../pages/Settings";
import { Topicos } from "../pages/Topicos";
import { Shell } from "./Shell";

/** The routes of the app: the login, and the signed-in screens inside the Shell. */
export function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route element={<Shell />}>
        <Route index element={<Ofertas />} />
        <Route path="topicos" element={<Topicos />} />
        <Route path="fontes" element={<Fontes />} />
        <Route path="ajustes" element={<Settings />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
