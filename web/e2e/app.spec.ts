import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { expect, test, type Page } from "@playwright/test";

// Each test creates new users: unique emails avoid depending on execution order.
const unique = (name: string) => `${name.toLowerCase()}.${Date.now()}.${Math.floor(Math.random() * 1e6)}@example.com`;
const password = "senha-de-teste-123";
// Sign-up is rate limited per IP (10 per 15 minutes) and every test here signs up, so each browser context
// gets its own address; the server trusts X-Forwarded-For from loopback.
const fakeIP = () => ({ "X-Forwarded-For": `10.${Math.floor(Math.random() * 250)}.${Math.floor(Math.random() * 250)}.${1 + Math.floor(Math.random() * 250)}` });
test.beforeEach(async ({ context }) => context.setExtraHTTPHeaders(fakeIP()));

// Topics belong to the whole household, not to a user, and the other tests expect none: whatever a test (or its failed attempt) left
// behind is deleted through the API after each test, so a retry starts clean and one failure cannot cascade into the next tests.
test.afterEach(async ({ page }) => {
  const list = await page.request.get("/api/topics");
  if (!list.ok()) return; // not signed in (the test signed out, or failed before sign-up): nothing of ours to delete
  const { topics } = (await list.json()) as { topics: { id: number }[] };
  for (const t of topics) await page.request.delete(`/api/topics/${t.id}`);
});

// The first account of a fresh database is the administrator and needs no code. signUp saves its e-mail here (e2e-data is
// wiped on every run), so a later test can sign in as the administrator.
const adminFile = "e2e-data/admin-email.txt";

/** Makes a single-use invite code with `ofertas invite` on the e2e server's database (same path as playwright.config.ts). */
function newInvite(): string {
  const out = execFileSync("go", ["run", "./cmd/ofertas", "invite"], {
    cwd: "..",
    env: { ...process.env, OFERTAS_DB_PATH: "web/e2e-data/ofertas.db" },
    encoding: "utf8",
  });
  const code = /Código: ([A-Z0-9-]+)/.exec(out)?.[1];
  if (!code) throw new Error(`no invite code in: ${out}`);
  return code;
}

// The code is made before the page opens: the form asks for it only while a valid one exists.
async function signUp(page: Page, name: string, email = unique(name), code = newInvite()) {
  await page.goto("/");
  await expect(page).toHaveURL(/\/login$/); // without a session, it lands on the login
  // the toggle only shows once the server has said how sign-up works, so the field decision below is stable
  await page.getByRole("button", { name: "Criar uma conta" }).click();
  await page.getByLabel("Como você gostaria de ser chamado?").fill(name);
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByLabel("Repita a senha").fill(password);
  // the very first account of a fresh database needs no code; every later one does
  const codeField = page.getByLabel("Código de convite");
  if (await codeField.count()) await codeField.fill(code);
  else writeFileSync(adminFile, email);
  await page.getByRole("button", { name: "Criar conta" }).click();
  return email;
}

/** signUp, then waits for the first screen. */
async function signUpAndEnter(page: Page, name: string) {
  const email = await signUp(page, name);
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeVisible();
  return email;
}

test("sign up lands on Ofertas, and the three destinations are empty", async ({ page }) => {
  await signUpAndEnter(page, "Ana");
  await expect(page.getByText("Crie um tópico e o app avisa quando aparecer uma oferta.")).toBeVisible();

  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Tópicos" }).click();
  await expect(page).toHaveURL(/\/topicos$/);
  await expect(page.getByRole("heading", { name: "Tópicos" })).toBeVisible();
  await expect(page.getByText(/Nenhum tópico ainda/)).toBeVisible();

  await nav.getByRole("link", { name: "Fontes" }).click();
  await expect(page).toHaveURL(/\/fontes$/);
  await expect(page.getByRole("heading", { name: "Fontes" })).toBeVisible();
});

test("the + button opens the Novo tópico sheet", async ({ page }) => {
  await signUpAndEnter(page, "Beto");
  await page.getByRole("button", { name: "Novo tópico" }).filter({ visible: true }).first().click();
  const sheet = page.getByRole("dialog");
  await expect(sheet.getByRole("heading", { name: "Novo tópico" })).toBeVisible();
  await sheet.getByRole("button", { name: "Fechar" }).click();
  await expect(sheet).toBeHidden();
});

test("session: sign out and back in, with a wrong password rejected", async ({ page }) => {
  const email = await signUpAndEnter(page, "Caio");
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await page.getByRole("button", { name: "Sair" }).click();
  await expect(page).toHaveURL(/\/login$/);

  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha", { exact: true }).fill("errada-errada");
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("E-mail ou senha incorretos")).toBeVisible();

  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeVisible();
});

test("layout follows the viewport: bottom nav on a phone, sidebar on a desktop", async ({ page, isMobile }) => {
  await signUpAndEnter(page, "Lia");
  const bottomNav = page.locator("nav.tabbar");
  const sidebar = page.locator("aside.sidebar");
  if (isMobile) {
    await expect(bottomNav).toBeVisible();
    await expect(sidebar).toBeHidden();
  } else {
    await expect(sidebar).toBeVisible();
    await expect(bottomNav).toBeHidden();
  }
});

test("invite code: a wrong code is refused, the right one creates the account", async ({ page }) => {
  await signUpAndEnter(page, "Dona"); // makes sure an account exists, so the next sign-ups need the code
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await page.getByRole("button", { name: "Sair" }).click();
  await expect(page).toHaveURL(/\/login$/);

  const code = newInvite();
  await signUp(page, "Intruso", unique("Intruso"), "not-the-right-code");
  await expect(page.getByText("O cadastro está fechado. Peça um convite.")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeHidden();

  // same form, now with the right code
  await page.getByLabel("Código de convite").fill(code);
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeVisible();
});

// The delete flow is part of what this test checks; the afterEach above removes the topic if the test fails before reaching it.
test("a new topic created through the sheet is listed, and Ofertas says nothing matched yet", async ({ page }) => {
  await signUpAndEnter(page, "Eva");
  const topicName = "Teclado mecânico";
  await page.getByRole("button", { name: "Novo tópico" }).filter({ visible: true }).first().click();
  const sheet = page.getByRole("dialog");
  await sheet.getByLabel("Nome", { exact: true }).fill(topicName);
  await sheet.getByLabel("Preço máximo").fill("300");
  await expect(sheet.getByRole("button", { name: "Remover mecânico" })).toBeVisible(); // the name's words are proposed as "Deve conter"
  await sheet.getByRole("button", { name: "Criar" }).click();
  await expect(sheet).toBeHidden();
  await expect(page.getByText("Tópico criado")).toBeVisible();

  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Tópicos" }).click();
  const row = page.getByRole("button", { name: /Teclado mecânico/ });
  await expect(row).toBeVisible();
  await expect(row).toContainText("até R$ 300");

  await nav.getByRole("link", { name: "Ofertas" }).click();
  await expect(page.getByRole("button", { name: "Teclado mecânico" })).toBeVisible(); // its filter chip
  await expect(page.getByText(/Nenhuma oferta combinou ainda/)).toBeVisible();

  await nav.getByRole("link", { name: "Tópicos" }).click();
  await row.click();
  await page.getByRole("dialog").getByRole("button", { name: "Excluir tópico" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Confirmar exclusão" }).click();
  await expect(page.getByText("Tópico excluído")).toBeVisible();
  await expect(row).toBeHidden();
});

test("an invited account switches off and unfollows its own sources, is told why a channel is refused, and the shipped sources stay as they were", async ({ page }) => {
  await signUpAndEnter(page, "Fabi");
  const nav = page.getByRole("navigation", { name: "Navegação" }).filter({ visible: true });
  await nav.getByRole("link", { name: "Fontes" }).click();
  await expect(page.getByRole("region", { name: "Como funciona" })).toBeVisible();
  await expect(page.getByText("5 de 15 canais")).toBeVisible();

  const shipped = page.getByRole("switch", { name: "VRL Melhores Promoções" });
  await expect(shipped).toHaveAttribute("aria-checked", "true");
  await shipped.click();
  await expect(shipped).toHaveAttribute("aria-checked", "false");
  await page.reload();
  await expect(shipped).toHaveAttribute("aria-checked", "false");
  await shipped.click();
  await expect(shipped).toHaveAttribute("aria-checked", "true");

  await expect(page.getByRole("button", { name: /Promobit/ })).toHaveCount(0); // Promobit: a switch only, no way to unfollow

  await page.getByRole("button", { name: "Adicionar canal" }).click();
  const sheet = page.getByRole("dialog");
  await expect(sheet.getByRole("group", { name: "O que pode adicionar" })).toBeVisible();
  await sheet.getByLabel("@ do canal").fill("https://wa.me/5511999999999");
  await sheet.getByRole("button", { name: "Adicionar" }).click();
  await expect(sheet.getByText("O WhatsApp não é suportado. Procure o mesmo canal no Telegram.")).toBeVisible();
  await sheet.getByLabel("@ do canal").fill("vrlofertas");
  await sheet.getByRole("button", { name: "Adicionar" }).click();
  await expect(sheet.getByText("Você já segue este canal.")).toBeVisible();
  await sheet.getByRole("button", { name: "Fechar" }).click();

  await page.getByRole("button", { name: /KaBuM/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Deixar de seguir" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Confirmar" }).click();
  await expect(page.getByText("Você deixou de seguir este canal")).toBeVisible();
  await expect(page.getByText("4 de 15 canais")).toBeVisible();
  await expect(page.getByRole("switch", { name: /KaBuM/ })).toHaveCount(0);
  await expect(shipped).toBeVisible(); // the others are untouched
});

test("Ajustes shows the alerts and the digest controls", async ({ page }) => {
  await signUpAndEnter(page, "Gabi");
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await expect(page.getByRole("heading", { name: "Ajustes" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Enviar notificação de teste" })).toBeVisible();
  await expect(page.getByRole("switch", { name: "Resumo diário por e-mail" })).toBeVisible();
  await expect(page.getByLabel("Hora do resumo")).toHaveValue("20");
  await expect(page.getByText(/Consultas do app hoje: \d+ de \d+/)).toBeVisible();
});

test("Ajustes shows no Administração group to an invited account", async ({ page }) => {
  await signUpAndEnter(page, "Hugo");
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await expect(page.getByRole("heading", { name: "Ajustes" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Notificações", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Administração" })).toHaveCount(0);
});

test("the administrator removes an invited account, which can no longer sign in", async ({ page }) => {
  const adminEmail = readFileSync(adminFile, "utf8");
  const name = "Pessoa Removível";
  const email = await signUp(page, name, unique("Removivel"));
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await page.getByRole("button", { name: "Sair" }).click();
  await expect(page).toHaveURL(/\/login$/);

  await page.getByLabel("E-mail").fill(adminEmail);
  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByRole("heading", { name: "Ofertas", exact: true })).toBeVisible();
  await page.getByRole("link", { name: "Ajustes" }).first().click();
  await expect(page.getByRole("heading", { name: "Administração" })).toBeVisible();
  await expect(page.getByText("Você", { exact: true })).toBeVisible();
  await expect(page.getByText("Remove também os tópicos e o histórico. Não dá para desfazer.")).toBeVisible();

  await page.getByRole("button", { name: `Remover ${name}` }).click();
  await page.getByRole("button", { name: `Confirmar remoção de ${name}` }).click();
  await expect(page.getByText("Pessoa removida")).toBeVisible();
  await expect(page.getByText(email)).toHaveCount(0);

  await page.getByRole("button", { name: "Sair" }).click();
  await expect(page).toHaveURL(/\/login$/);
  await page.getByLabel("E-mail").fill(email);
  await page.getByLabel("Senha", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Entrar" }).click();
  await expect(page.getByText("E-mail ou senha incorretos")).toBeVisible();
});
