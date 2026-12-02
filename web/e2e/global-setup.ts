import type { FullConfig } from "@playwright/test";

/** The administrator of the e2e run: the first account of the fresh database, made through the API before any test. */
export const adminEmail = "administrador.e2e@example.com";
export const adminPassword = "senha-de-teste-123";

/** Signs up the administrator (the first account needs no invite code) and shares its e-mail and password with the tests through the environment. */
export default async function globalSetup(config: FullConfig) {
  const baseURL = config.projects[0].use.baseURL;
  const res = await fetch(`${baseURL}/api/auth/register`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Forwarded-For": "10.250.250.250" },
    body: JSON.stringify({ name: "Administrador", email: adminEmail, password: adminPassword }),
  });
  if (res.status !== 201) throw new Error(`could not create the administrator: ${res.status} ${await res.text()}`);
  process.env.E2E_ADMIN_EMAIL = adminEmail;
  process.env.E2E_ADMIN_PASSWORD = adminPassword;
}
