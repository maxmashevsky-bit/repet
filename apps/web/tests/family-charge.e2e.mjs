import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { randomUUID } from "node:crypto";
import { registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;

test("parent transfer, adjusted credit, classroom debit and linked homework", {
  skip: !baseURL && "Use scripts/ci-browser.sh",
  timeout: 240000,
}, async t => {
  assert.equal(new URL(baseURL).hostname, "127.0.0.1");
  const pw = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = pw.expect.configure({ timeout: 45000 });
  const browser = await pw.chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());

  async function account(role, name) {
    const context = await browser.newContext({ baseURL, viewport: { width: role === "student" ? 390 : 1360, height: 850 } });
    const page = await context.newPage();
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
  const learner = await account("student", "Ученик");
  const invitation = await teacher.call("POST", "invitations", { student_email: learner.user.email }, 201);
  const rel = await learner.call("POST", "invitations/" + invitation.token + "/accept", {}, 201);
  const plan = await teacher.call("GET", "tutor-planner");
  plan.students = [{ id: randomUUID(), relation_id: rel.id, name: learner.user.display_name, price_kopecks: 150000,
    duration: 60, subject: "", contact: "" }];
  await teacher.call("PUT", "tutor-planner", plan);

  const parent = await account("student", "Родитель");
  const invitationToFamily = await learner.call("POST", "family/invitations", {
    guardian_email: parent.user.email, confirm_share: true,
  }, 201);
  const token = new URLSearchParams(new URL(invitationToFamily.accept_url,baseURL).hash.slice(1)).get("token");
  await parent.call("POST", "family/invitations/accept", {token});
  const now = Date.now();
  const lesson = await teacher.call("POST", "lessons", {
    relation_id: rel.id, title: "Тестовый урок физики", starts_at: new Date(now + 7200000).toISOString(),
    ends_at: new Date(now + 10800000).toISOString(),
  }, 201);
  const tp = teacher.page;
  const pp = parent.page;
  const sp = learner.page;
  async function checkBalance(units) {
    for (const actor of [parent, learner]) {
      const [row] = await actor.call("GET", "family/students/" + learner.user.id + "/billing");
      assert.equal(row.balance, units);
      assert.equal(row.remaining_kopecks, units * 150000);
    }
  }
  await pp.goto("/family/" + learner.user.id);
  await expect(pp.getByRole("heading",{name:"Тестовый урок физики"}).first()).toBeVisible();
  await pp.goto("/family/" + learner.user.id + "?view=billing");
  const balance = pp.locator("#billing");
  await balance.getByRole("spinbutton").fill("4");
  await balance.getByLabel("Переведено, ₽").fill("4500");
  const receipt = await balance.getByText("Пакет занятий", {exact:true}).screenshot();
  await balance.locator("input[type=file]").setInputFiles({name:"test.png",mimeType:"image/png",buffer:receipt});
  await balance.getByRole("button", {name:"Отправить чек на проверку"}).click();
  await expect(balance.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  await checkBalance(0);
  await tp.goto("/dashboard");
  const pending = tp.locator("section[aria-labelledby=teacher-payment-summary]");
  await expect(pending).toContainText(/4\s*500\s*₽/);
  await pending.getByRole("link",{name:"Все заявки"}).click();
  await tp.getByRole("button", {name:"Проверить чек"}).click();
  const dialog = tp.getByRole("dialog",{name:"Проверка оплаты"});
  await dialog.getByLabel("Фактически поступило, ₽").fill("4500");
  await dialog.getByLabel("Зачислить занятий").fill("3");
  const confirm = dialog.getByRole("button",{name:"Подтвердить оплату"});
  await expect(confirm).toBeDisabled();
  await dialog.getByLabel("Причина расхождения или отказа").fill("Согласованы три занятия");
  const tab = await tp.context().newPage();
  await tab.goto(tp.url());
  await tab.getByRole("button", { name: "Проверить чек" }).click();
  const second = tab.getByRole("dialog", { name: "Проверка оплаты" });
  await second.getByLabel("Фактически поступило, ₽").fill("4500");
  await second.getByLabel("Зачислить занятий").fill("3");
  await second.getByLabel("Причина расхождения или отказа").fill("Согласованы три занятия");
  tp.once("dialog", d => d.accept());
  tab.once("dialog", d => d.accept());
  await Promise.all([confirm.click(), second.getByRole("button", { name: "Подтвердить оплату" }).click()]);
  await expect(tab.getByText("Оплата подтверждена. Баланс обновлён.")).toBeVisible();
  await tab.close();
  await expect(tp.getByText("Оплата подтверждена. Баланс обновлён.")).toBeVisible();
  await checkBalance(3);
  await tp.goto("/dashboard");
  await tp.getByRole("link",{name:"Открыть занятие",exact:true}).click();
  await tp.getByRole("button",{name:"Начать занятие",exact:true}).click();
  await tp.getByRole("button",{name:"Завершить занятие",exact:true}).click();
  await checkBalance(3);
  await tp.getByRole("button",{name:"Завершить и списать",exact:true}).click();
  const issue = tp.getByRole("link",{name:"Выдать ДЗ",exact:true});
  await expect(issue).toBeVisible();
  await checkBalance(2);
  await issue.click();
  const form = tp.locator("#create-assignment");
  await expect(form.getByText(/После выдачи напоминание/)).toBeVisible();
  const title = "Домашняя работа по физике";
  const titleField = form.getByLabel("Название", { exact: true });
  await expect(titleField).toHaveValue(/^ДЗ · /);
  await titleField.fill(title);
  await expect(titleField).toHaveValue(title);
  await form.getByLabel("Условие",{exact:true}).fill("Повторить правило и привести пример.");
  await form.locator("input[type=datetime-local]").fill(new Date(now + 2*86400000).toISOString().slice(0,16));
  await form.getByRole("button",{name:"Назначить задание"}).click();
  await expect(form.getByText("Задание назначено ученику.")).toBeVisible();
  const final = await teacher.call("GET","lessons/"+lesson.id+"/workflow");
  assert.ok(final.homework_sent_at);
  assert.equal(final.homework_due_at,null);
  await sp.goto("/tasks");
  await expect(sp.getByText(title,{exact:true}).first()).toBeVisible();
  await pp.reload();
  await expect(balance.getByText("2 зан.",{exact:true})).toBeVisible();
  assert.equal(await pp.evaluate(() => document.documentElement.scrollWidth > innerWidth),false);
  await pp.goto("/family/" + learner.user.id + "?view=billing");
  const refund = pp.getByRole("button", {name: "Запросить возврат"});
  pp.once("dialog", dialog => dialog.dismiss());
  await refund.click();
  await expect(refund).toBeVisible();
  pp.once("dialog", dialog => dialog.accept());
  await refund.click();
  await expect(pp.getByText("Запрос передан преподавателю")).toBeVisible();
  await pp.reload();
  await expect(pp.getByText("Запрос передан преподавателю")).toBeVisible();
  await tp.goto("/family?view=refunds#refund-requests");
  const refunds = tp.locator("#refund-requests");
  await expect(refunds).toContainText(parent.user.display_name);
  await expect(refunds.locator("article")).toHaveCount(1);
  await checkBalance(2);

});
