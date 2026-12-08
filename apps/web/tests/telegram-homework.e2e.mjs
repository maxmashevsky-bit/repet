import assert from "node:assert/strict";
import { randomInt, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import test from "node:test";
import { enrollFixtureMFA, registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_TELEGRAM_E2E_URL;

function loopbackOrigin(value, protocol) {
  const url = new URL(value);
  assert.ok(url.protocol === protocol && url.hostname === "127.0.0.1" && url.origin === value);
  return url.origin;
}

async function downloadAttachment(page, list, file) {
  const link = list.getByRole("link", { name: file.name, exact: true });
  await link.waitFor({ state: "visible" });
  const [download] = await Promise.all([page.waitForEvent("download"), link.click()]);
  assert.equal(download.suggestedFilename(), file.name);
  const downloaded = await readFile(await download.path());
  if (file.mimeType === "application/pdf") {
    assert.deepEqual(downloaded, file.buffer);
    return;
  }

  // The server reconstructs images. Compare the decoded content after download.
  const [original, received] = await page.evaluate(async ([before, after, mimeType]) => {
    return Promise.all([before, after].map(async data => {
      const bytes = Uint8Array.from(atob(data), byte => byte.charCodeAt(0));
      const image = await createImageBitmap(new Blob([bytes], { type: mimeType }));
      const canvas = new OffscreenCanvas(image.width, image.height);
      const context = canvas.getContext("2d");
      context.drawImage(image, 0, 0);
      const { width, height, data: pixels } = context.getImageData(0, 0, image.width, image.height);
      image.close();
      return { width, height, pixels: Array.from(pixels) };
    }));
  }, [file.buffer.toString("base64"), downloaded.toString("base64"), file.mimeType]);
  assert.equal(received.width, original.width);
  assert.equal(received.height, original.height);
  if (file.mimeType === "image/png") {
    assert.deepEqual(received.pixels, original.pixels);
  } else {
    // JPEG is lossy when reconstructed. Use a mean absolute error per channel.
    const error = received.pixels.reduce((total, value, index) => total + Math.abs(value - original.pixels[index]), 0);
    assert.ok(error / received.pixels.length < 10, "Downloaded JPEG differs from the submitted image");
  }
}

function pdfFixture() {
  const pdf = "%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"
    + "2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n"
    + "3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>\nendobj\n";
  const xref = [1, 2, 3].map(id => `${String(pdf.indexOf(`${id} 0 obj`)).padStart(10, "0")} 00000 n \n`).join("");
  return Buffer.from(`${pdf}xref\n0 4\n0000000000 65535 f \n${xref}trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n${pdf.length}\n%%EOF\n`);
}

test("Telegram emulator links three accounts and opens homework, calendar and family results", {
  skip: !baseURL && "Set REPET_TELEGRAM_E2E_URL for the isolated Telegram stand",
  timeout: 360_000,
}, async t => {
  const origin = loopbackOrigin(baseURL, "https:");
  const emulator = loopbackOrigin(process.env.LEARNING_TELEGRAM_BOT_API_URL, "http:");
  const { chromium, request, expect: baseExpect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = baseExpect.configure({ timeout: 25_000 });
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  const apiContexts = [];
  t.after(async () => {
    await browser.close();
    await Promise.all(apiContexts.map(api => api.dispose()));
  });

  async function profile(role, name, width) {
    const api = await request.newContext({ baseURL: origin, ignoreHTTPSErrors: true });
    apiContexts.push(api);
    const credentials = {
      role, display_name: name, email: `qa-telegram-${randomUUID()}@example.test`,
      password: `QA-Telegram-${randomUUID()}!`, accept_terms: true,
    };
    const { user } = await registerFixture(api, origin, credentials);
    const recoveryCodes = role === "tutor" && process.env.LEARNING_TELEGRAM_USE_BRIDGE === "true"
      ? await enrollFixtureMFA(api, credentials.password) : [];
    const context = await browser.newContext({
      baseURL: origin, ignoreHTTPSErrors: true, acceptDownloads: true,
      timezoneId: "Europe/Moscow", viewport: { width, height: 900 },
    });
    const page = await context.newPage();
    return { api, context, credentials, page, user, recoveryCodes };
  }

  async function openAfterLogin({ context, credentials, page, recoveryCodes }, href) {
    const url = new URL(href, origin);
    assert.equal(url.origin, origin);
    await context.clearCookies();
    await page.goto(url.href, { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(/^https:\/\/127\.0\.0\.1:\d+\/login\?/);
    await page.getByLabel("Электронная почта", { exact: true }).fill(credentials.email);
    await page.getByLabel("Пароль", { exact: true }).fill(credentials.password);
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    if (recoveryCodes.length) {
      await page.getByLabel("Код из приложения или резервный код").fill(recoveryCodes.shift());
      await page.getByRole("button", { name: "Войти", exact: true }).click();
    }
    await expect(page).toHaveURL(url.href);
  }

  async function fixture(path, body) {
    const response = await fetch(`${emulator}${path}`, {
      method: body === undefined ? "GET" : "POST",
      body: JSON.stringify(body), signal: AbortSignal.timeout(5000),
    });
    assert.ok(response.ok, "Telegram fixture request failed");
    return response.json();
  }

  let updateID = Date.now();
  async function sendStart(chatID, displayName, code) {
    const { messages } = await fixture("/state");
    await fixture("/update", { update_id: ++updateID, message: {
      chat: { id: chatID, type: "private" },
      from: { id: chatID, is_bot: false, first_name: displayName },
      text: `/start ${code}`,
    } });
    await expect.poll(async () => (await fixture("/state")).messages.slice(messages.length)
      .some(message => message.chat_id === chatID)).toBe(true);
  }

  async function connect({ page }, chat, competitor) {
    await page.bringToFront();
    await page.goto("/settings#telegram", { waitUntil: "domcontentloaded" });
    const settings = page.locator("#telegram");
    await settings.getByRole("button", { name: "Подключить Telegram", exact: true }).click();
    const link = settings.getByRole("link", { name: "Открыть Telegram", exact: true });
    const href = new URL(await link.getAttribute("href"));
    assert.equal(href.origin, "https://t.me");
    assert.equal(href.pathname, `/${process.env.LEARNING_TELEGRAM_BOT_USERNAME}`);
    const code = href.searchParams.get("start") || "";
    assert.ok(/^[A-Za-z0-9_-]{1,64}$/.test(code), "Expected a valid Telegram start parameter");
    await sendStart(chat.id, chat.name, code);
    if (competitor) await sendStart(competitor.id, competitor.name, code);
    await expect(settings.getByText(chat.name, { exact: false })).toBeVisible();
    if (competitor) await expect(settings.getByText(competitor.name, { exact: false })).toHaveCount(0);
    await settings.getByRole("button", { name: "Подтвердить подключение", exact: true }).click();
    await expect(settings.getByRole("button", { name: "Отключить Telegram", exact: true })).toBeVisible();
  }

  async function notification(chatID, label, destination, after = 0) {
    let received;
    await expect.poll(async () => {
      const { messages } = await fixture("/state");
      received = messages.find(message => message.chat_id === chatID && message.message_id > after
        && message.reply_markup?.inline_keyboard?.flat().some(button => button.text === label));
      return Boolean(received);
    }).toBe(true);
    const { url } = received.reply_markup.inline_keyboard.flat().find(button => button.text === label);
    const target = new URL(url);
    assert.equal(target.origin, origin);
    assert.equal(target.pathname, destination);
    return { href: target.href, id: received.message_id, text: received.text };
  }

  const teacher = await profile("tutor", "Преподаватель вложений", 1440);
  const student = await profile("student", "Ученик вложений", 375);
  const parent = await profile("student", "Родитель ученика", 375);
  const relation = await teacher.api.post("/api/v1/invitations", { data: { student_email: student.user.email } });
  assert.equal(relation.status(), 201);
  const { token } = await relation.json();
  assert.equal((await student.api.post(`/api/v1/invitations/${token}/accept`, { data: {} })).status(), 201);

  await openAfterLogin(teacher, "/settings");
  await openAfterLogin(student, "/family");
  await student.page.getByRole("textbox", { name: "Email родителя", exact: true }).fill(parent.user.email);
  await student.page.getByRole("checkbox", { name: "Разрешаю просмотр моего расписания, заданий и учебных результатов.", exact: true }).check();
  await student.page.getByRole("button", { name: "Создать приглашение", exact: true }).click();
  const invitation = student.page.getByRole("textbox", { name: "Личная ссылка для родителя", exact: true });
  await expect(invitation).toBeVisible();
  await openAfterLogin(parent, "/dashboard");
  await parent.page.goto(await invitation.inputValue(), { waitUntil: "domcontentloaded" });
  await parent.page.getByRole("checkbox", { name: "Подтверждаю родительскую связь и получение доступа к учебным данным.", exact: true }).check();
  await parent.page.getByRole("button", { name: "Подтвердить доступ", exact: true }).click();
  const reportPath = `/family/${student.user.id}`;
  await expect(parent.page).toHaveURL(origin + reportPath);

  const chatBase = randomInt(1_000_000_000, 2_000_000_000);
  const teacherChat = { id: chatBase, name: "Тест Telegram Преподаватель" };
  const studentChat = { id: chatBase + 1, name: "Тест Telegram Ученик" };
  const parentChat = { id: chatBase + 2, name: "Тест Telegram Родитель" };
  await connect(teacher, teacherChat);
  await connect(student, studentChat, { id: chatBase + 3, name: "Другой Telegram" });
  await connect(parent, parentChat);
  t.diagnostic("Три аккаунта подтвердили подключение. Второй чат не перехватил ссылку ученика.");

  const image = await browser.newPage({ viewport: { width: 80, height: 80 } });
  await image.setContent('<div style="background:#375c3b;color:white;width:60px;height:40px">7</div>');
  const sample = image.locator("div");
  const png = { name: "condition.png", mimeType: "image/png", buffer: await sample.screenshot() };
  const jpg = { name: "solution.jpg", mimeType: "image/jpeg", buffer: await sample.screenshot({ type: "jpeg" }) };
  await image.close();
  const pdf = { name: "condition.pdf", mimeType: "application/pdf", buffer: pdfFixture() };
  const revision = { ...pdf, name: "solution-v2.pdf" };
  const title = `Домашняя работа с файлами ${randomUUID().slice(0, 8)}`;
  const feedback = "Проверены файлы и исправление";
  const due = new Intl.DateTimeFormat("sv-SE", { timeZone: "Europe/Moscow" }).format(new Date(Date.now() + 3 * 86_400_000));

  await fixture("/retry-once", { chat_id: studentChat.id, retry_after: 1 });
  await teacher.page.goto("/tasks", { waitUntil: "domcontentloaded" });
  await teacher.page.getByRole("link", { name: "Создать задание", exact: true }).click();
  const form = teacher.page.locator("#create-assignment");
  await form.getByRole("combobox", { name: "Ученик", exact: true }).selectOption(student.user.id);
  await form.getByLabel("Название", { exact: true }).fill(title);
  await form.getByLabel("Прикрепить фото или PDF", { exact: true }).setInputFiles([png, pdf]);
  await form.getByLabel("Срок сдачи", { exact: true }).fill(`${due}T18:00`);
  await form.getByLabel("Максимум баллов", { exact: true }).fill("10");
  const response = teacher.page.waitForResponse(result => result.url().endsWith("/api/v1/assignments") && result.request().method() === "POST");
  await form.getByRole("button", { name: "Назначить задание", exact: true }).click();
  const created = await response;
  assert.equal(created.status(), 201);
  const { id } = await created.json();
  const assignmentPath = `/tasks/${id}`;
  const assigned = await notification(studentChat.id, "Открыть задание", assignmentPath);
  const { attempts } = await fixture("/state");
  const sendAttempts = attempts.filter(attempt => attempt.chat_id === studentChat.id);
  const failed = sendAttempts.findIndex(attempt => attempt.status === 429);
  assert.ok(failed >= 0, "The emulator did not return the planned rate limit error");
  assert.equal(sendAttempts[failed + 1]?.status, 200);
  assert.ok(sendAttempts[failed + 1].at - sendAttempts[failed].at >= 950, "Delivery must respect retry_after");
  t.diagnostic("Задание сохранилось, хотя Telegram вернул 429. После retry_after пришла кнопка задания.");

  await openAfterLogin(student, assigned.href);
  const work = student.page.locator(".text-assignment-page");
  await expect(work.getByRole("heading", { name: title, exact: true })).toBeVisible();
  await downloadAttachment(student.page, work.getByRole("list", { name: "Файлы задания" }), png);
  await downloadAttachment(student.page, work.getByRole("list", { name: "Файлы задания" }), pdf);
  const answerFiles = work.getByLabel("Прикрепить фото или PDF", { exact: true });
  await expect(answerFiles).toBeEnabled();
  await answerFiles.setInputFiles(jpg);
  await expect(work.getByRole("button", { name: `Убрать ${jpg.name}`, exact: true })).toBeVisible();
  await work.getByRole("button", { name: "Отправить на проверку", exact: true }).click();
  const submitted = await notification(teacherChat.id, "Проверить работу", assignmentPath, assigned.id);
  await openAfterLogin(teacher, submitted.href);
  await downloadAttachment(teacher.page, teacher.page.getByRole("list", { name: "Файлы ответа" }), jpg);
  await teacher.page.getByLabel("Комментарий преподавателя", { exact: true }).fill("Замените вложение");
  await teacher.page.getByRole("button", { name: "На исправление", exact: true }).click();

  const returned = await notification(studentChat.id, "Открыть задание", assignmentPath, submitted.id);
  await student.page.goto(returned.href, { waitUntil: "domcontentloaded" });
  await expect(answerFiles).toBeEnabled();
  await answerFiles.setInputFiles(revision);
  await expect(work.getByRole("button", { name: `Убрать ${revision.name}`, exact: true })).toBeVisible();
  await work.getByRole("button", { name: "Отправить на проверку", exact: true }).click();
  const resubmitted = await notification(teacherChat.id, "Проверить работу", assignmentPath, returned.id);
  await teacher.page.goto(resubmitted.href, { waitUntil: "domcontentloaded" });
  const attachments = teacher.page.getByRole("list", { name: "Файлы ответа" });
  await downloadAttachment(teacher.page, attachments, revision);
  await expect(attachments.getByRole("link", { name: jpg.name, exact: true })).toHaveCount(0);
  await teacher.page.getByLabel("Баллы", { exact: true }).fill("8");
  await teacher.page.getByLabel("Комментарий преподавателя", { exact: true }).fill(feedback);
  await teacher.page.getByRole("button", { name: "Принять", exact: true }).click();

  const studentResult = await notification(studentChat.id, "Посмотреть результат", assignmentPath, resubmitted.id);
  const parentResult = await notification(parentChat.id, "Посмотреть результат", reportPath, resubmitted.id);
  for (const message of [assigned, submitted, returned, resubmitted, studentResult, parentResult]) {
    for (const privateText of [title, student.user.display_name, "Замените вложение", feedback, png.name, jpg.name, revision.name, "8 / 10"]) {
      assert.ok(!message.text.includes(privateText), "Telegram message contained private homework details");
    }
  }
  await student.page.goto(studentResult.href, { waitUntil: "domcontentloaded" });
  await expect(student.page.getByText("Оценка: 8 / 10", { exact: true })).toBeVisible();
  await expect(student.page.getByText(`Комментарий преподавателя: ${feedback}`, { exact: true })).toBeVisible();
  const parentDestination = new URL(parentResult.href);
  assert.equal(parentDestination.searchParams.get("view"), "assignments");
  assert.equal(parentDestination.searchParams.get("assignment"), id);
  await openAfterLogin(parent, parentResult.href);
  const familyResult = parent.page.locator(".family-section article").filter({ hasText: title });
  await expect(familyResult.getByRole("heading", { name: title, exact: true })).toBeVisible();
  await expect(familyResult).toContainText("8 / 10");
  t.diagnostic("Кнопки открыли работу и семейный результат после входа, файлы совпали, ученик и родитель увидели 8 / 10.");

  const relations = await teacher.api.get("/api/v1/relations");
  assert.equal(relations.status(), 200);
  const pupil = (await relations.json()).relations.find(item => item.student_id === student.user.id);
  assert.ok(pupil, "The teacher must have an active relation with the pupil");
  const original = new Date(Date.now() + 80 * 60_000);
  const next = new Date(Date.now() + 20 * 60_000);
  const ends = start => new Date(start.getTime() + 60 * 60_000);
  const localDate = new Intl.DateTimeFormat("sv-SE", {
    timeZone: "Europe/Moscow", year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });
  const createLesson = await teacher.api.post("/api/v1/lessons", { data: {
    relation_id: pupil.id, title: `Занятие ${randomUUID().slice(0, 8)}`,
    starts_at: original.toISOString(), ends_at: ends(original).toISOString(),
  } });
  assert.equal(createLesson.status(), 201);
  const lesson = await createLesson.json();
  const calendar = new URLSearchParams({ view: "day", date: localDate.format(original).slice(0, 10), lesson: lesson.id });
  await teacher.page.goto(`/calendar?${calendar}`, { waitUntil: "domcontentloaded" });
  const schedule = teacher.page.locator(".calendar-workflow");
  await schedule.getByRole("button", { name: "Перенести занятие", exact: true }).click();
  await schedule.getByLabel("Начало (время устройства)", { exact: true }).fill(localDate.format(next).replace(" ", "T"));
  await schedule.getByLabel("Конец (время устройства)", { exact: true }).fill(localDate.format(ends(next)).replace(" ", "T"));
  await schedule.getByRole("button", { name: "Сохранить новое время", exact: true }).click();
  const moved = await notification(studentChat.id, "Открыть календарь", "/calendar", studentResult.id);
  assert.match(moved.text, /Занятие перенесено/);
  const teacherLesson = await notification(teacherChat.id, "Открыть занятие", "/calendar", resubmitted.id);
  const studentLesson = await notification(studentChat.id, "Открыть занятие", "/calendar", studentResult.id);
  const parentLesson = await notification(parentChat.id, "Открыть занятие", reportPath, parentResult.id);
  for (const message of [moved, teacherLesson, studentLesson, parentLesson]) {
    assert.equal(new URL(message.href).searchParams.get("lesson"), lesson.id);
    assert.ok(!message.text.includes(lesson.title));
  }
  await openAfterLogin(student, studentLesson.href);
  await expect(student.page.locator(".calendar-main .notice")).toContainText(lesson.title);
  await parent.page.goto(parentLesson.href, { waitUntil: "domcontentloaded" });
  await expect(parent.page.locator(".family-section")).toContainText(lesson.title);
  await teacher.page.goto(teacherLesson.href, { waitUntil: "domcontentloaded" });
  await schedule.getByRole("button", { name: "Отменить занятие", exact: true }).click();
  await schedule.getByRole("button", { name: "Подтвердить отмену", exact: true }).click();
  const cancelled = await notification(studentChat.id, "Открыть календарь", "/calendar", studentLesson.id);
  assert.match(cancelled.text, /Занятие отменено/);
  t.diagnostic("Преподаватель перенёс и отменил занятие. Ученик открыл карточку, родитель увидел занятие в семейном расписании.");

  await student.page.goto("/settings#telegram", { waitUntil: "domcontentloaded" });
  const settings = student.page.locator("#telegram");
  const category = settings.getByRole("checkbox", { name: "Назначения и сроки ДЗ", exact: true });
  await category.uncheck();
  await settings.getByRole("button", { name: "Сохранить уведомления", exact: true }).click();
  await expect(settings.getByText("Настройки уведомлений сохранены.", { exact: true })).toBeVisible();
  await settings.getByRole("button", { name: "Отключить Telegram", exact: true }).click();
  await expect(settings.getByText("Telegram не подключён", { exact: true })).toBeVisible();
  await connect(student, studentChat);
  await expect(category).not.toBeChecked();
  t.diagnostic("Категория ДЗ осталась отключена после отвязки и повторного подключения.");
});
