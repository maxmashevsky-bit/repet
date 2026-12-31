import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { randomUUID } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { dirname, join } from "node:path";
import { registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;

test("family payment, lesson and mixed homework with a manual correction", {
  skip: !baseURL && "Use scripts/ci-browser.sh",
  timeout: 240000,
}, async t => {
  assert.equal(new URL(baseURL).hostname, "127.0.0.1");
  const pw = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = pw.expect.configure({ timeout: 35000 });
  const browser = await pw.chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());

  async function account(role, name, width) {
    const page = await browser.newPage({ baseURL, viewport: { width, height: role === "tutor" ? 1080 : 900 } });
    const password = "Repet-QA!" + randomUUID();
    const { user } = await registerFixture(page.request, baseURL, {
      role, email: "file-homework-" + randomUUID() + "@example.test", display_name: name, password, accept_terms: true,
    });
    async function call(method, path, data, status = 200) {
      const response = await page.request.fetch("/api/v1/" + path, { method, data, headers: { Origin: baseURL } });
      assert.equal(response.status(), status, method + " " + path + " " + await response.text());
      if (status !== 204) return response.json();
    }
    await call("POST", "family/billing/reauthenticate", { password }, 204);
    return { page, user, call };
  }

  async function screenshot(page, name) {
    const directory = process.env.REPET_QA_SCREENSHOTS;
    if (!directory) return;
    const target = join(directory, name + ".png");
    await mkdir(dirname(target), { recursive: true });
    await page.screenshot({ path: target, fullPage: true, animations: "disabled" });
  }
  async function fit(page) {
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
  }

  const tutor = await account("tutor", "Преподаватель · учебный стенд", 1360);
  const learner = await account("student", "Алекс · учебный стенд", 390);
  const guardian = await account("student", "Родитель · учебный стенд", 390);
  const tp = tutor.page;
  const sp = learner.page;
  const gp = guardian.page;
  const invite = await tutor.call("POST", "invitations", { student_email: learner.user.email }, 201);
  const relation = await learner.call("POST", "invitations/" + invite.token + "/accept", {}, 201);
  const family = await learner.call("POST", "family/invitations", { guardian_email: guardian.user.email, confirm_share: true }, 201);
  const token = new URLSearchParams(new URL(family.accept_url, baseURL).hash.slice(1)).get("token");
  await guardian.call("POST", "family/invitations/accept", { token });
  const plan = await tutor.call("GET", "tutor-planner");
  plan.students = [{ id: randomUUID(), relation_id: relation.id, name: learner.user.display_name, price_kopecks: 150000, duration: 60, subject: "", contact: "" }];
  await tutor.call("PUT", "tutor-planner", plan);
  const starts = Date.now() + 3600000;
  const lesson = await tutor.call("POST", "lessons", {
    relation_id: relation.id, title: "Урок алгебры", starts_at: new Date(starts).toISOString(),
    ends_at: new Date(starts + 3600000).toISOString(),
  }, 201);

  await gp.goto("/family/" + learner.user.id + "?view=billing");
  const balance = gp.locator("#billing");
  await balance.getByRole("spinbutton").fill("4");
  await balance.getByLabel("Переведено, ₽").fill("4500");
  const sample = await balance.getByText("Пакет занятий", { exact: true }).screenshot();
  await balance.locator("input[type=file]").setInputFiles({ name: "test-receipt.png", mimeType: "image/png", buffer: sample });
  await balance.getByRole("button", { name: "Отправить чек на проверку" }).click();
  await expect(balance.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  await tutor.page.goto("/family?view=payments#payment-queue");
  await tp.getByRole("button", { name: "Проверить чек" }).click();
  const review = tp.getByRole("dialog", { name: "Проверка оплаты" });
  await review.getByLabel("Фактически поступило, ₽").fill("4500");
  await review.getByLabel("Зачислить занятий").fill("3");
  await review.getByLabel("Причина расхождения или отказа").fill("Согласованы три занятия");
  await screenshot(tp, "01-payment-review");
  tp.once("dialog", dialog => dialog.accept());
  await review.getByRole("button", { name: "Подтвердить оплату" }).click();
  await expect(tp.getByText("Оплата подтверждена. Баланс обновлён.")).toBeVisible();
  const balancePath = "family/students/" + learner.user.id + "/billing";
  async function checkBalance(count) {
    for (const actor of [guardian, learner]) {
      const [row] = await actor.call("GET", balancePath);
      assert.equal(row.balance, count);
      assert.equal(row.remaining_kopecks, count * 150000);
    }
  }
  await checkBalance(3);
  const workflow = "lessons/" + lesson.id + "/workflow";
  const begun = await tutor.call("PATCH", workflow, { action: "start", revision: 0 });
  await checkBalance(3);
  const finished = await tutor.call("PATCH", workflow, { action: "finish", revision: begun.revision, expected_kind: "paid", expected_kopecks: 150000 });
  await checkBalance(2);
  assert.ok(finished.homework_due_at);

  await tp.goto("/tasks?fromLesson=" + lesson.id + "&student=" + learner.user.id);
  await tp.getByRole("link", { name: "Работа из файла" }).click();
  await expect(tp.getByRole("heading", { name: "Работа из файла" })).toBeVisible();
  const title = "Алгебра · учебный вариант";
  await tp.getByLabel("Название работы").fill(title);
  const pdfPath = process.env.REPET_TEST_PDF;
  await tp.getByLabel(/Лист заданий/).setInputFiles(pdfPath || { name: "worksheet.png", mimeType: "image/png", buffer: sample });
  await expect(tp.getByText("Версия", { exact: false }).last()).toBeVisible();
  await tp.getByLabel("Срок сдачи").fill(await tp.evaluate(() => {
    const date = new Date(Date.now() + 2 * 86400000);
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  }));
  const dueField = tp.getByLabel("Срок сдачи");
  const due = await dueField.inputValue();
  await expect(tp.getByRole("status").filter({ hasText: /Сохранено · Версия/ })).toBeVisible();
  await tp.reload();
  await expect(tp.getByLabel("Срок сдачи")).toHaveValue(due);
  await tp.getByLabel("Комментарий ученику").fill("Загрузите решение одним файлом или напишите ход решения.");
  await tp.getByRole("button", { name: "Редактировать №12", exact: true }).click();
  for (let i = 0; i < 8; i++) await tp.getByRole("button", { name: "Выше", exact: true }).click();
  await tp.getByRole("button", { name: "Вставить ответы" }).click();
  await tp.getByLabel("Правильные ответы по одному в строке").fill("1\n2\n3\n4\n5\n6\n7\n8\n9\n10");
  await tp.getByRole("button", { name: "Применить ключи" }).click();
  await tp.getByRole("button", { name: "Параметры", exact: true }).click();
  await expect(tp.getByText("Ключи · 10 из 10")).toBeVisible();
  await tp.getByRole("button", { name: "Сохранить в библиотеку" }).click();
  await expect(tp.getByRole("button", { name: "Выдать задание" })).toBeEnabled();
  await expect(tp.getByRole("status").filter({ hasText: /Сохранено · Версия/ })).toBeVisible();
  await screenshot(tp, "02-homework-editor");
  await fit(tp);
  await tp.setViewportSize({ width: 390, height: 900 });
  await expect(tp.getByRole("heading", { name: "Состав работы" })).toBeVisible();
  await fit(tp);
  await screenshot(tp, "08-teacher-mobile");
  await tp.setViewportSize({ width: 1360, height: 1080 });
  await tp.getByRole("button", { name: "Выдать задание" }).click();
  const open = tp.getByRole("link", { name: "Открыть задание", exact: true });
  await expect(open).toBeVisible();
  const workPath = await open.getAttribute("href");
  const workID = workPath.split("/").at(-1);
  const apiPath = "assignments/" + workID + "/file-homework";
  const issued = await learner.call("GET", apiPath);
  assert.ok(issued.condition);
  assert.ok(issued.document.questions.every(q => !("key" in q)));
  assert.equal(issued.history.length, 0);
  await guardian.call("GET", apiPath, undefined, 404);
  await guardian.call("GET", apiPath + "/files/" + issued.condition.id, undefined, 404);
  assert.ok((await tutor.call("GET", workflow)).homework_sent_at);
  await sp.goto(workPath);
  await expect(sp.getByRole("heading", { name: title })).toBeVisible();
  const numbers = issued.document.questions.flatMap((q, i) => q.type === "long_text" ? [] : [i + 1]);
  const draftRoute = "**/file-homework/draft";
  await sp.route(draftRoute, route => route.abort("internetdisconnected"), { times: 1 });
  await sp.getByLabel("Ответ №" + numbers[0], { exact: true }).fill("1");
  await expect(sp.getByText("Черновик не сохранён.", { exact: false })).toBeVisible();
  await sp.getByRole("button", { name: "Повторить сохранение" }).click();
  await expect(sp.getByText("Черновик сохранён")).toBeVisible();
  await sp.reload();
  await expect(sp.getByLabel("Ответ №" + numbers[0], { exact: true })).toHaveValue("1");
  for (let i = 1; i < numbers.length; i++) {
    await sp.getByLabel("Ответ №" + numbers[i], { exact: true }).fill(i < 8 ? String(i + 1) : "99");
  }
  await sp.getByLabel("Прикрепить фото или PDF").setInputFiles({ name: "written-fixture.png", mimeType: "image/png", buffer: sample });
  await sp.getByLabel("Общее решение или комментарий").fill("Решения приложены.");
  await expect(sp.getByText("Черновик сохранён")).toBeVisible();
  const studentDraft = await learner.call("GET", apiPath);
  await tutor.call("GET", apiPath + "/files/" + studentDraft.draft.files[0].id, undefined, 404);
  if (pdfPath) {
    await sp.getByRole("button", { name: "Вариант" }).click();
    await sp.getByRole("button", { name: "Показать PDF" }).click();
    await expect(sp.getByRole("img", { name: "Страница 1 PDF с условиями" })).toBeVisible();
    await sp.getByRole("button", { name: "Ответы", exact: true }).click();
  }
  await screenshot(sp, "03-student-mobile");
  await fit(sp);
  await sp.setViewportSize({ width: 1360, height: 900 });
  await expect(sp.getByRole("heading", { name: "Лист заданий" })).toBeVisible();
  await expect(sp.getByRole("heading", { name: "Тестовая часть" })).toBeVisible();
  await fit(sp);
  await sp.setViewportSize({ width: 390, height: 900 });
  sp.once("dialog", dialog => dialog.accept());
  await sp.getByRole("button", { name: "Сдать работу", exact: true }).click();
  await expect(sp.getByText("8/10 · 80%")).toBeVisible();
  await screenshot(sp, "04-test-result");
  await tp.goto("/tasks");
  const queue = tp.locator("#review-assignments");
  await expect(queue.getByText(title)).toBeVisible();
  await queue.getByRole("link", { name: "Проверить" }).click();
  await tp.getByLabel("Мой отчёт").fill("Ход решения понятен. Проверь знак в №13.");
  await tp.getByRole("button", { name: "Сохранить черновик" }).click();
  await expect(tp.getByText("Черновик отчёта сохранён.")).toBeVisible();
  assert.equal((await learner.call("GET", apiPath)).history[0].report_draft, undefined);
  await tp.getByText("Отметки по номерам и баллы", { exact: true }).click();
  await tp.getByLabel("Отметка №13", { exact: true }).selectOption("redo");
  await tp.getByRole("button", { name: "Предпросмотр отчёта" }).click();
  await screenshot(tp, "05-teacher-review");
  await tp.getByRole("button", { name: "Отправить отчёт" }).click();
  await expect(tp.getByRole("heading", { name: "Отчёт преподавателя" })).toBeVisible();
  await sp.reload();
  await expect(sp.getByRole("heading", { name: "Исправление", exact: true })).toBeVisible();
  await sp.getByText("Написать решение к отдельному номеру").click();
  await expect(sp.getByLabel("Решение №13", { exact: true })).toBeVisible();
  await expect(sp.getByLabel("Решение №14", { exact: true })).toHaveCount(0);
  await sp.getByLabel("Решение №13", { exact: true }).fill("Исправила знак и проверила подстановкой.");
  await sp.getByRole("button", { name: "Отправить исправление" }).click();
  await expect(sp.getByText("Решения отправлены.", { exact: false })).toBeVisible();
  const corrected = await learner.call("GET", apiPath);
  assert.equal(corrected.history.length, 2);
  assert.equal(corrected.history[0].test.correct, 8);
  assert.equal(corrected.history[1].test, undefined);
  await tp.reload();
  await tp.getByLabel("Мой отчёт").fill("Исправление принято. Работа завершена.");
  await tp.getByRole("button", { name: "Отправить отчёт" }).click();
  await expect(tp.getByText(/Сдать до.+Завершено/)).toBeVisible();
  await expect(tp.getByText("Исправление принято. Работа завершена.", { exact: true })).toBeVisible();
  const conversations = await tutor.call("GET", "messages/conversations");
  const conversation = conversations.conversations.find(item => item.student_id === learner.user.id);
  await tp.goto("/messages?conversation=" + conversation.id);
  await expect(tp.getByRole("link", { name: "Открыть сдачу" })).toHaveCount(4);
  await screenshot(tp, "06-chat");
  await gp.goto("/family/" + learner.user.id + "?view=assignments&assignment=" + workID);
  await expect(gp.getByRole("heading", { name: title })).toBeVisible();
  await expect(gp.getByText("8 / 10", { exact: true })).toBeVisible();
  await expect(gp.getByText("written-fixture.png")).toHaveCount(0);
  await screenshot(gp, "07-family-mobile");
  await fit(gp);
  await gp.setViewportSize({ width: 1360, height: 900 });
  await expect(gp.getByRole("heading", { name: title })).toBeVisible();
  await fit(gp);
  await checkBalance(2);
});
