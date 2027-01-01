import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { randomUUID } from "node:crypto";
import { registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;

test("self-pay receipt, teacher review and one debit on the shared balance", {
  skip: !baseURL && "Use scripts/ci-browser.sh",
  timeout: 180000,
}, async t => {
  assert.equal(new URL(baseURL).hostname, "127.0.0.1");
  const pw = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = pw.expect.configure({ timeout: 25000 });
  const browser = await pw.chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());

  async function account(role, name) {
    const page = await browser.newPage({ baseURL, viewport: { width: role === "student" ? 390 : 1360, height: 850 } });
    const password = "Repet-QA!" + randomUUID();
    const { user } = await registerFixture(page.request, baseURL, {
      role, email: "billing-" + randomUUID() + "@example.test", display_name: name, password, accept_terms: true,
    });
    async function call(method, path, data, status = 200) {
      const r = await page.request.fetch("/api/v1/" + path, { method, data, headers: { Origin: baseURL } });
      assert.equal(r.status(), status, method + " " + path);
      if (status !== 204) return r.json();
    }
    await call("POST", "family/billing/reauthenticate", { password }, 204);
    return { page, user, call };
  }
  const teacher = await account("tutor", "Тестовый преподаватель");
  const learner = await account("student", "Взрослый ученик");
  const invitation = await teacher.call("POST", "invitations", { student_email: learner.user.email }, 201);
  const rel = await learner.call("POST", "invitations/" + invitation.token + "/accept", {}, 201);
  const plan = await teacher.call("GET", "tutor-planner");
  plan.students = [{ id: randomUUID(), relation_id: rel.id, name: learner.user.display_name, price_kopecks: 150050,
    duration: 60, subject: "", contact: "" }];
  await teacher.call("PUT", "tutor-planner", plan);
  await teacher.call("PATCH", "family/relations/" + rel.id + "/billing", {
    billing_revision: 0, self_payment: true, payment_instructions: "Демо без перевода",
  });

  const page = learner.page;
  await page.goto("/family#billing");
  const balance = page.locator("#billing");
  await expect(balance.getByText("Демо без перевода")).toBeVisible();
  for (const n of [1, 2, 3, 4, 8, 16]) {
    await balance.getByRole("button", { name: String(n), exact: true }).click();
    await expect(balance.getByRole("spinbutton")).toHaveValue(String(n));
    const total = await balance.getByText(/^К оплате /).textContent();
    assert.equal(Number(total.replace(/[^0-9,]/g, "").replace(",", ".")), n * 1500.5);
  }
  await balance.getByRole("button", { name: "Другое" }).click();
  await balance.getByRole("spinbutton").fill("5");
  const receipt = await page.getByText("Демо без перевода").screenshot();
  await balance.locator('input[type="file"]').setInputFiles({ name: "demo.png", mimeType: "image/png", buffer: receipt });
  await balance.getByRole("button", { name: "Отправить чек на проверку" }).click();
  await expect(balance.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  await expect(balance.getByText("0 зан.", { exact: true })).toBeVisible();

  await teacher.page.goto("/family?view=payments#payment-queue");
  const queue = teacher.page.locator("#payment-queue");
  await expect(queue.getByText(/Занятий 5/)).toBeVisible();
  await queue.getByRole("button", {name:"Проверить чек"}).click();
  const review = teacher.page.getByRole("dialog", {name:"Проверка оплаты"});
  const confirm = review.getByRole("button", { name: "Подтвердить оплату" });
  await expect(confirm).toBeDisabled();
  await review.getByLabel("Фактически поступило, ₽").fill("7502,50");
  await review.getByLabel("Зачислить занятий").fill("5");
  teacher.page.once("dialog", dialog => dialog.accept());
  await confirm.click();
  await expect(queue.getByText("Оплата подтверждена. Баланс обновлён.")).toBeVisible();

  const starts = Date.now() + 3600000;
  const lesson = await teacher.call("POST", "lessons", {
    relation_id: rel.id, title: "Тест оплаты", starts_at: new Date(starts).toISOString(),
    ends_at: new Date(starts + 3600000).toISOString(),
  }, 201);
  const workflow = "lessons/" + lesson.id + "/workflow";
  const started = await teacher.call("PATCH", workflow, { action: "start", revision: 0 });
  assert.equal(started.balance, 5);
  await teacher.call("PATCH", workflow, {
    action: "finish", revision: started.revision, expected_kind: "paid", expected_kopecks: 150050,
  });
  await page.bringToFront();
  await balance.getByRole("button", { name: "Обновить", exact: true }).click();
  await expect(balance.getByText("4 зан.", { exact: true })).toBeVisible();
  const [accountBalance] = await learner.call("GET", "family/students/" + learner.user.id + "/billing");
  assert.equal(accountBalance.remaining_kopecks, 600200);
});
