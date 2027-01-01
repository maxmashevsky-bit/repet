import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { randomUUID } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { dirname, join } from "node:path";
import { issueTutorInvitation, confirmationLink } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;

test("family payment, lesson and mixed homework with a manual correction", {
  skip: !baseURL && "Use scripts/ci-browser.sh",
  timeout: 240000,
}, async t => {
  assert.equal(new URL(baseURL).hostname, "127.0.0.1");
  const pw = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = pw.expect.configure({ timeout: 25000 });
  const browser = await pw.chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());

  async function account(role, name, width, studentInvite, invitedEmail) {
    const page = await browser.newPage({ baseURL, viewport: { width, height: role === "tutor" ? 1080 : 900 } });
    page.setDefaultTimeout(25000);
    const email = invitedEmail ?? "audit-" + randomUUID() + "@example.test";
    const password = "Repet-QA!" + randomUUID();
    const invitation = role === "tutor" ? (await issueTutorInvitation(baseURL, email)).href : studentInvite;
    if (invitation) {
      await page.goto(invitation);
      await page.getByRole("link", { name: "Регистрация", exact: true }).click();
    } else await page.goto("/register");
    await page.getByLabel("Имя и фамилия", { exact: true }).fill(name);
    await page.getByLabel("Электронная почта", { exact: true }).fill(email);
    await page.getByLabel("Пароль", { exact: true }).fill(password);
    await page.getByRole("checkbox").check();
    const create = page.getByRole("button", { name: "Создать аккаунт", exact: true });
    for (let i=0;i<3;i++) {
      const [r] = await Promise.all([page.waitForResponse(r => r.url().endsWith("/auth/register")), create.click()]);
      if (r.status() !== 429) { assert.equal(r.status(),201); break; }
      await page.waitForTimeout(1200);
    }
    await expect(page.getByRole("heading", { name: "Подтвердите почту" })).toBeVisible();
    await page.goto(await confirmationLink(baseURL, email));
    await page.getByRole("button", { name: "Подтвердить электронную почту" }).click();
    await expect(page.getByRole("heading", { name: "Почта подтверждена" })).toBeVisible();
    await screenshot(page, "00-" + (role === "tutor" ? "a-teacher" : studentInvite ? "b-learner" : "c-guardian"));
    if (invitation) {
      await page.getByRole("button", { name: "Вернуться к приглашению" }).click();
      await page.getByRole("button", { name: "Принять приглашение" }).click();
    } else await page.getByRole("button", { name: "Открыть кабинет" }).click();
    await expect(page).toHaveURL(baseURL + "/dashboard");
    const user = await call("GET", "me");
    assert.equal(user.role, role);
    async function call(method, path, data, status = 200) {
      const response = await page.request.fetch("/api/v1/" + path, { method, data, headers: { Origin: baseURL } });
      assert.equal(response.status(), status, method + " " + path + " " + await response.text());
      if (status !== 204) return response.json();
    }
    async function authorize() {
      const field = page.getByLabel("Пароль", { exact: true }).first();
      await expect(field.or(page.locator("#billing article").first()).first()).toBeVisible();
      if (await field.isVisible()) {
        await field.fill(password);
        await page.getByRole("button", { name: "Подтвердить", exact: true }).first().click();
        await expect(field).toHaveCount(0);
      }
    }
    async function signInAgain() {
      await page.goto("/settings");
      await Promise.all([
        page.waitForResponse(r => r.url().endsWith("/auth/logout") && r.ok()),
        page.locator(".settings-nav").getByRole("button", { name: "Выйти" }).click(),
      ]);
      await page.goto("/login");
      await page.getByLabel("Электронная почта", { exact: true }).fill(email);
      await page.getByLabel("Пароль", { exact: true }).fill(password);
      await page.getByRole("button", { name: "Войти", exact: true }).click();
      await expect(page).toHaveURL(baseURL + "/dashboard");
    }
    return { page, user, call, authorize, signInAgain };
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
  const tp = tutor.page;
  await tp.goto("/dashboard#invite-student");
  const invitation = tp.locator("#invite-student");
  await expect(invitation.getByLabel("Почта ученика")).toBeVisible();
  const studentEmail = "audit-" + randomUUID() + "@example.test";
  await invitation.getByLabel("Почта ученика").fill(studentEmail);
  await invitation.getByRole("button", { name: "Создать приглашение" }).click();
  const link = invitation.getByLabel("Ссылка для ученика");
  await expect(link).toBeVisible();
  const learner = await account("student", "Алекс · учебный стенд", 390, await link.inputValue(), studentEmail);
  const guardian = await account("student", "Родитель · учебный стенд", 390);
  const sp = learner.page;
  const gp = guardian.page;
  await sp.goto("/family");
  await sp.getByLabel("Email родителя").fill(guardian.user.email);
  await sp.getByRole("checkbox", { name: /Разрешаю просмотр/ }).check();
  await sp.getByRole("button", { name: "Создать приглашение" }).click();
  const parentLink = sp.getByLabel("Личная ссылка для родителя");
  await expect(parentLink).toBeVisible();
  await gp.goto(await parentLink.inputValue());
  await gp.getByRole("checkbox", { name: /Подтверждаю родительскую связь/ }).check();
  await gp.getByRole("button", { name: "Подтвердить доступ" }).click();
  await expect(gp.locator(".family-summary")).toBeVisible();
  await screenshot(gp, "00-d-family");
  await tp.goto("/calendar/planner");
  await tp.getByRole("button", { name: "Добавить ученика", exact: true }).first().click();
  const card = tp.getByRole("dialog");
  await card.getByLabel("Аккаунт ученика").selectOption({ label: learner.user.display_name });
  await card.getByLabel("Цена за урок, ₽").fill("1500");
  await screenshot(tp, "00-e-price");
  await card.getByRole("button", { name: "Сохранить ученика" }).click();
  await expect(card).toHaveCount(0);
  await tp.goto("/family");
  await tutor.authorize();
  await tp.getByRole("combobox", { name: "Ученик", exact: true }).selectOption(learner.user.id);
  await tp.getByText("Реквизиты и самостоятельная оплата").click();
  await tp.getByLabel("Инструкция для перевода").fill("Тестовые реквизиты · без перевода");
  tp.once("dialog", d => d.accept());
  await Promise.all([tp.waitForResponse(r => r.url().endsWith("/billing") && r.request().method() === "PATCH" && r.ok()),
    tp.getByRole("button", { name: "Сохранить настройки" }).click()]);
  await tp.goto("/calendar");
  await tp.getByRole("button", { name: "Добавить занятие" }).click();
  const form = tp.locator("#calendar-lesson-form");
  await form.getByLabel("Тема").fill("Урок алгебры");
  const start = Date.now() + 3600000;
  for (const [i, label] of ["Начало", "Конец"].entries()) {
    const local = new Date(start + i * 3600000);
    await form.getByLabel(new RegExp(label)).fill(new Date(+local - local.getTimezoneOffset() * 60000).toISOString().slice(0, 16));
  }
  await screenshot(tp, "00-f-calendar");
  const [created] = await Promise.all([tp.waitForResponse(r => r.url().endsWith("/lessons") && r.status() === 201),
    form.getByRole("button", { name: "Создать" }).click()]);
  const lesson = await created.json();
  await gp.goto("/family/" + learner.user.id + "?view=billing");
  await guardian.authorize();
  await expect(gp.getByText("Тестовые реквизиты · без перевода")).toBeVisible();
  const balance = gp.locator("#billing");
  await balance.getByRole("spinbutton").fill("4");
  await balance.getByLabel("Переведено, ₽").fill("4500");
  const sample = await balance.getByText("Пакет занятий", { exact: true }).screenshot();
  await balance.locator("input[type=file]").setInputFiles({ name: "test-receipt.png", mimeType: "image/png", buffer: sample });
  await balance.getByRole("button", { name: "Отправить чек на проверку" }).click();
  await expect(balance.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  await expect(balance.getByText("0 зан.", { exact: true })).toBeVisible();
  await screenshot(gp, "00-g-pending");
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
  await sp.goto("/family#billing");
  await learner.authorize();
  await expect(sp.locator("#billing").getByText("3 зан.", { exact: true })).toBeVisible();
  await screenshot(sp, "01-credited");
  await checkBalance(3);
  const workflow = "lessons/" + lesson.id + "/workflow";
  await tp.goto("/dashboard");
  await tp.getByRole("link", { name: "Открыть занятие", exact: true }).click();
  await tp.getByRole("button", { name: "Начать занятие", exact: true }).click();
  await tp.getByRole("button", { name: "Завершить занятие", exact: true }).click();
  await checkBalance(3);
  await expect(tp.getByRole("button", { name: "Завершить и списать", exact: true })).toBeEnabled();
  await screenshot(tp, "01-a-preview");
  await tp.getByRole("button", { name: "Завершить и списать", exact: true }).click();
  const issue = tp.getByRole("link", { name: "Выдать ДЗ", exact: true });
  await expect(issue).toBeVisible();
  await checkBalance(2);
  await gp.reload();
  await expect(gp.locator("#billing").getByText("2 зан.", { exact: true })).toBeVisible();
  await screenshot(gp, "01-c-balance");
  await screenshot(tp, "01-b-debit");
  await issue.click();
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
  await tp.goto("/messages");
  await expect(tp.getByRole("link", { name: "Открыть сдачу" })).toHaveCount(1);
  await screenshot(tp, "04-a-inbox");
  const chatURL = tp.url();
  const compose = tp.getByRole("textbox", { name: "Сообщение", exact: true });
  await compose.fill("Черновик во время проверки");
  await tp.getByRole("link", { name: "Открыть сдачу" }).click();
  const chatReview = tp.getByRole("dialog", { name: "Проверка задания" });
  await expect(chatReview.getByLabel("Мой отчёт")).toBeVisible();
  await expect(tp).toHaveURL(chatURL);
  await chatReview.getByLabel("Мой отчёт").fill("Ход решения понятен. Проверь знак в №13.");
  await chatReview.getByRole("button", { name: "Сохранить черновик" }).click();
  await expect(chatReview.getByText("Черновик отчёта сохранён.")).toBeVisible();
  assert.equal((await learner.call("GET", apiPath)).history[0].report_draft, undefined);
  await chatReview.getByText("Отметки по номерам и баллы", { exact: true }).click();
  await chatReview.getByLabel("Отметка №13", { exact: true }).selectOption("redo");
  await chatReview.getByLabel("Пояснение №13", { exact: true }).fill("В третьей строке нужен минус.");
  await chatReview.getByRole("button", { name: "Предпросмотр отчёта" }).click();
  await screenshot(tp, "05-teacher-review");
  await chatReview.getByRole("button", { name: "Отправить отчёт" }).click();
  await expect(chatReview.getByRole("heading", { name: "Отчёт преподавателя" })).toBeVisible();
  await chatReview.getByRole("button", { name: "Закрыть проверку" }).click();
  await expect(compose).toHaveValue("Черновик во время проверки");
  await expect(tp).toHaveURL(chatURL);
  await sp.reload();
  await expect(sp.getByRole("heading", { name: "Исправление", exact: true })).toBeVisible();
  await expect(sp.getByText(/В третьей строке нужен минус/)).toBeVisible();
  await sp.getByText("Написать решение к отдельному номеру").click();
  await expect(sp.getByLabel("Решение №13", { exact: true })).toBeVisible();
  await expect(sp.getByLabel("Решение №14", { exact: true })).toHaveCount(0);
  await sp.getByLabel("Решение №13", { exact: true }).fill("Исправила знак и проверила подстановкой.");
  await screenshot(sp, "05-a-correction");
  await sp.getByRole("button", { name: "Отправить исправление" }).click();
  await expect(sp.getByText("Решения отправлены.", { exact: false })).toBeVisible();
  const corrected = await learner.call("GET", apiPath);
  assert.equal(corrected.history.length, 2);
  assert.equal(corrected.history[0].test.correct, 8);
  assert.equal(corrected.history[1].test, undefined);
  const latest = tp.locator('a[href$="?attempt=2"]').last();
  await latest.click();
  await chatReview.getByLabel("Мой отчёт").fill("Исправление принято. Работа завершена.");
  await chatReview.getByRole("button", { name: "Отправить отчёт" }).click();
  await expect(chatReview.getByText(/Сдать до.+Завершено/)).toBeVisible();
  await expect(chatReview.getByText("Исправление принято. Работа завершена.", { exact: true })).toBeVisible();
  await screenshot(tp, "05-b-completed");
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
  await learner.signInAgain();
  await sp.goto("/family#billing");
  await learner.authorize();
  await expect(sp.locator("#billing").getByText("2 зан.", { exact: true })).toBeVisible();
  await checkBalance(2);
  await screenshot(sp, "07-relogin");
  await fit(gp);
  await gp.setViewportSize({ width: 1360, height: 900 });
  await expect(gp.getByRole("heading", { name: title })).toBeVisible();
  await fit(gp);
  await checkBalance(2);
});
