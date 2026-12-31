import assert from "node:assert/strict";
import { randomInt, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";
import test from "node:test";
import { enrollFixtureMFA, registerFixture } from "./auth-fixtures.mjs";

const site = process.env.REPET_TELEGRAM_E2E_URL;

test("Telegram inline buttons and web payment actions share the same records", {
  skip: !site && "Set REPET_TELEGRAM_E2E_URL for the isolated Telegram stand",
  timeout: 360_000,
}, async t => {
  const origin = new URL(site);
  const emulator = new URL(process.env.LEARNING_TELEGRAM_BOT_API_URL);
  assert.equal(origin.hostname, "127.0.0.1");
  assert.equal(origin.protocol, "https:");
  assert.equal(emulator.hostname, "127.0.0.1");
  assert.equal(emulator.protocol, "http:");
  const { chromium, request, expect: baseExpect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = baseExpect.configure({ timeout: 20_000 });
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  const contexts = [];
  t.after(async () => {
    await browser.close();
    await Promise.all(contexts.map(context => context.dispose()));
  });

  async function api(context, method, path, input, status = 200) {
    const res = await context.fetch(`/api/v1/${path}`, { method, data: input, headers: { Origin: origin.origin } });
    assert.equal(res.status(), status, `${method} ${path}: ${await res.text()}`);
    return status === 204 ? undefined : res.json();
  }

  async function profile(role, name, email = `qa-buttons-${randomUUID()}@example.test`) {
    const context = await request.newContext({ baseURL: origin.origin, ignoreHTTPSErrors: true });
    contexts.push(context);
    const password = `Buttons-${randomUUID()}!`;
    const { user } = await registerFixture(context, origin.origin, { role, display_name: name, email, password, accept_terms: true });
    if (role === "tutor") await enrollFixtureMFA(context, password);
    const web = await browser.newContext({
      storageState: await context.storageState(), baseURL: origin.origin,
      ignoreHTTPSErrors: true, acceptDownloads: true, timezoneId: "Europe/Moscow",
      viewport: role === "tutor" ? { width: 1360, height: 900 } : { width: 390, height: 844 },
    });
    web.setDefaultTimeout(20_000);
    return { api: context, page: await web.newPage(), user, password };
  }

  async function fixture(path, input) {
    const response = await fetch(new URL(path, emulator), {
      method: input === undefined ? "GET" : "POST", body: JSON.stringify(input), signal: AbortSignal.timeout(5000),
    });
    assert.ok(response.ok, `Telegram fixture ${path}: ${response.status}`);
    return response.json();
  }

  const keyboard = message => message.reply_markup?.inline_keyboard?.flat() || [];
  const pressed = new Set();
  const button = (message, label) => {
    const item = keyboard(message).find(candidate => candidate.text === label);
    assert.ok(item, `Missing "${label}" in [${keyboard(message).map(candidate => candidate.text).join(", ")}]`);
    return item;
  };
  let updateID = Date.now();
  const person = (id, name = "Тест") => ({ id, first_name: name });
  const chat = id => ({ id, type: "private" });
  async function receive(id, since, predicate, timeout = 20_000, protectedContent = true) {
    let found;
    await expect.poll(async () => {
      found = (await fixture("/state")).messages.find(m => m.message_id > since && m.chat_id === id && predicate(m));
      return found?.text || "";
    }, { timeout }).not.toBe("");
    assert.equal(found.protect_content, protectedContent);
    return found;
  }
  async function send(id, input, expected, name, protectedContent) {
    const { messages } = await fixture("/state");
    await fixture("/update", {
      update_id: ++updateID, message: { chat: chat(id), from: person(id, name), ...(typeof input === "string" ? { text: input } : input) }
    });
    return receive(id, messages.length, message => expected.test(message.text), undefined, protectedContent);
  }
  async function press(message, label, expected) {
    const item = button(message, label);
    assert.ok(item.callback_data);
    const { messages } = await fixture("/state");
    const id = `button-${++updateID}`;
    await fixture("/update", {
      update_id: updateID,
      callback_query: { id, from: person(message.chat_id), message: { chat: chat(message.chat_id) }, data: item.callback_data },
    });
    await expect.poll(async () => (await fixture("/state")).callbacks.some(callback => callback.callback_query_id === id)).toBe(true);
    pressed.add(label);
    return expected ? receive(message.chat_id, messages.length, reply => expected.test(reply.text)) : id;
  }
  async function open(page, message, label, path) {
    const url = new URL(button(message, label).url);
    assert.equal(url.origin, origin.origin);
    if (path) assert.equal(url.pathname, path);
    await page.bringToFront();
    const response = await page.goto(url.href, { waitUntil: "domcontentloaded" });
    if (response) assert.ok(response.ok(), `Button "${label}" returned HTTP ${response.status()}`);
    await expect(page).toHaveURL(url.href);
    pressed.add(label);
    return url;
  }

  async function connect(profile, id, source, exerciseSettings = false) {
    const page = profile.page;
    await page.bringToFront();
    if (source) await open(page, source, "Продолжить в Репете", "/settings");
    else await page.goto("/settings#telegram");
    const panel = page.locator("#telegram");
    const connectButton = panel.getByRole("button", { name: "Подключить Telegram", exact: true });
    await connectButton.click();
    if (exerciseSettings) {
      await panel.getByRole("button", { name: "Обновить статус", exact: true }).click();
      await panel.getByRole("button", { name: "Отменить подключение", exact: true }).click();
      await expect(panel.getByText("Подключение отменено.")).toBeVisible();
      await connectButton.click();
    }
    const start = new URL(await panel.getByRole("link", { name: "Открыть Telegram", exact: true }).getAttribute("href"));
    assert.equal(start.origin, "https://t.me");
    assert.equal(start.pathname, `/${process.env.LEARNING_TELEGRAM_BOT_USERNAME}`);
    const reservation = await send(id, `/start ${start.searchParams.get("start")}`, /подтвердите/i, profile.user.display_name);
    await open(page, reservation, "Открыть настройки", "/settings");
    await panel.getByRole("button", { name: "Подтвердить подключение", exact: true }).click();
    await expect(panel.getByRole("button", { name: "Отключить Telegram", exact: true })).toBeVisible();
    return press(reservation, "Открыть меню", /меню кабинета/);
  }

  const ownerID = Number(process.env.TELEGRAM_BRIDGE_CHAT_ID);
  assert.ok(ownerID > 0 && /^qa-.*@example\.test$/.test(process.env.TUTOR_APPLICATION_OWNER_EMAIL));
  const studentID = randomInt(1_000_000_000, 1_800_000_000);
  const parentID = studentID + 1;
  const otherID = studentID + 2;
  const owner = await profile("tutor", "Проверка Преподаватель", process.env.TUTOR_APPLICATION_OWNER_EMAIL);
  const student = await profile("student", "Проверка Ученик");
  const parent = await profile("student", "Проверка Родитель");
  const other = await profile("tutor", "Проверка Второй преподаватель");
  t.diagnostic("Четыре тестовых аккаунта подтвердили почту, у преподавателей включена двухфакторная защита.");

  const invitation = await api(owner.api, "POST", "invitations", { student_email: student.user.email }, 201);
  const relation = await api(student.api, "POST", `invitations/${invitation.token}/accept`, {}, 201);
  const family = await api(student.api, "POST", "family/invitations", { guardian_email: parent.user.email, confirm_share: true }, 201);
  const familyLink = new URL(family.accept_url, origin);
  const familyToken = new URLSearchParams(familyLink.hash.slice(1)).get("token");
  assert.ok(familyToken);
  await api(parent.api, "POST", "family/invitations/accept", { token: familyToken });

  const roles = await send(studentID, "/start", /Выберите роль/);
  const childSetup = await press(roles, "Ученик", /Для меню ученика/);
  const parentSetup = await press(await send(parentID, "/start", /Выберите роль/), "Родитель", /семейный кабинет/);
  const tutorSetup = await press(await send(ownerID, "/start", /Выберите роль/), "Преподаватель", /двухфакторный вход/);
  await open(student.page, roles, "Записаться на занятия", "/");
  await expect(student.page.locator("#pricing")).toBeVisible();
  await press(childSetup, "Открыть меню", /Выберите роль/);
  const tutorMenu = await connect(owner, ownerID, tutorSetup);
  const studentMenu = await connect(student, studentID, childSetup, true);
  const parentMenu = await connect(parent, parentID, parentSetup);
  const otherMenu = await connect(other, otherID);
  await press(otherMenu, "Команды преподавателя", /\/addstudent/);
  await press(tutorMenu, "Команды преподавателя", /\/invite/);
  await press(studentMenu, "Подключить другую роль", /Выберите роль/);
  t.diagnostic("Пройдены кнопки трёх ролей, открытие лендинга, отмена и повторная привязка, подтверждение, меню двух преподавателей.");

  const settingsPage = student.page;
  await open(settingsPage, studentMenu, "Настройки уведомлений", "/settings");
  const panel = settingsPage.locator("#telegram");
  for (const label of ["Назначения и сроки ДЗ", "Сдача и результаты ДЗ", "Занятия"]) {
    const option = panel.getByRole("checkbox", { name: label, exact: true });
    const initial = await option.isChecked();
    await option.setChecked(!initial);
    await panel.getByRole("button", { name: "Сохранить уведомления", exact: true }).click();
    await expect(panel.getByText("Настройки уведомлений сохранены.")).toBeVisible();
    assert.equal(await option.isChecked(), !initial);
    await option.setChecked(initial);
    await panel.getByRole("button", { name: "Сохранить уведомления", exact: true }).click();
    await expect(panel.getByRole("button", { name: "Сохранить уведомления", exact: true })).toBeDisabled();
  }

  const roster = await press(tutorMenu, "Мои ученики", /Проверка Ученик/);
  await open(owner.page, roster, "Открыть на сайте", "/dashboard");
  const cards = await press(tutorMenu, "Карточки плана", /Карточки рабочего плана/);
  await open(owner.page, cards, "Открыть на сайте", "/calendar/planner");
  await owner.page.bringToFront();
  const siteCard = "Карточка из сайта";
  await owner.page.getByRole("button", { name: "Добавить ученика", exact: true }).first().click();
  const form = owner.page.getByRole("dialog");
  await form.getByLabel("Имя и фамилия").fill(siteCard);
  await form.getByLabel("Аккаунт ученика").selectOption(relation.id);
  await form.getByLabel("Цена за урок, ₽").fill("1500.50");
  await form.getByRole("button", { name: "Сохранить ученика" }).click();
  await expect(form).toHaveCount(0);
  await press(cards, "Обновить", /Карточка из сайта/);
  await send(ownerID, "/addstudent Карточка из Telegram", /Карточка сохранена/);
  await expect(owner.page.getByRole("row", { name: /Карточка из Telegram/ })).toBeVisible({ timeout: 40_000 });
  const otherCards = await press(otherMenu, "Карточки плана", /пока нет карточек/);
  assert.ok(!otherCards.text.includes(siteCard));
  const plan = await api(owner.api, "GET", "tutor-planner");
  plan.students.push(...Array.from({ length: 8 }, (_, i) => ({
    id: randomUUID(), name: `Карточка страницы ${i + 1}`, duration: 60, subject: "", contact: "", price_kopecks: 150050,
  })));
  await api(owner.api, "PUT", "tutor-planner", plan);
  const firstPage = await press(cards, "Обновить", /Карточка страницы 6/);
  const secondPage = await press(firstPage, "Дальше", /Карточка страницы 8/);
  await press(secondPage, "Назад", /Карточка из сайта/);
  t.diagnostic("Сайт → бот и бот → открытый сайт, раздельные планы преподавателей, обновление, вперёд и назад по карточкам.");

  const starts = new Date(Date.now() + 3 * 86_400_000);
  const due = new Date(starts.getTime() + 86_400_000);
  const lesson = await api(owner.api, "POST", "lessons", {
    relation_id: relation.id, title: "Занятие проверки кнопок", starts_at: starts.toISOString(),
    ends_at: new Date(starts.getTime() + 3600_000).toISOString(),
  }, 201);
  const homework = await api(owner.api, "POST", "assignments", {
    student_id: student.user.id, title: "Задание проверки кнопок", subject: "Математика", topic: "Дроби",
    body: "Решите пример.", due_at: due.toISOString(), max_score: 10,
  }, 201);
  const studentCalendar = await press(studentMenu, "Расписание", /Занятие проверки кнопок/);
  const lessonURL = await open(student.page, studentCalendar, lesson.title, "/calendar");
  assert.equal(lessonURL.searchParams.get("lesson"), lesson.id);
  await expect(student.page.getByText(lesson.title, { exact: true }).first()).toBeVisible();
  const studentTasks = await press(studentMenu, "Домашние задания", /Задание проверки кнопок/);
  await open(student.page, studentTasks, homework.title, `/tasks/${homework.id}`);
  await expect(student.page.getByRole("heading", { name: homework.title, exact: true })).toBeVisible();
  await open(student.page, studentTasks, "Открыть на сайте", "/tasks");
  const children = await press(parentMenu, "Расписание и ДЗ ребёнка", /Проверка Ученик/);
  const childCalendar = await press(children, student.user.display_name, /Занятие проверки кнопок/);
  await open(parent.page, childCalendar, lesson.title, `/family/${student.user.id}`);
  await expect(parent.page.getByRole("heading", { name: lesson.title, exact: true })).toBeVisible();
  const childTasks = await press(childCalendar, "Домашние задания", /Задание проверки кнопок/);
  await open(parent.page, childTasks, homework.title, `/family/${student.user.id}`);
  await expect(parent.page.getByRole("heading", { name: homework.title, exact: true })).toBeVisible();
  await press(childTasks, "Расписание", /Занятие проверки кнопок/);
  await press(childTasks, "Список детей", /Проверка Ученик/);
  await press(childTasks, "Открыть меню", /меню кабинета/);
  await press(tutorMenu, "Расписание", /Занятие проверки кнопок/);
  await press(tutorMenu, "Домашние задания", /Задание проверки кнопок/);
  t.diagnostic("Открыты расписание, ДЗ, ссылки на конкретное занятие и задание, переключатели родителя и возврат в меню.");

  const image = await browser.newPage({ viewport: { width: 100, height: 80 } });
  await image.setContent('<div style="background:#304f4c;color:white;width:60px;height:40px">1500</div>');
  const png = await image.locator("div").screenshot();
  const jpg = await image.locator("div").screenshot({ type: "jpeg" });
  await image.locator("div").evaluate(element => { element.textContent = "Чек №4"; });
  const chatPNG = await image.locator("div").screenshot();
  await image.close();

  const queue = owner.page.locator("#payment-queue");
  await open(owner.page, tutorMenu, "Чеки на проверку", "/family");
  async function unlock(page, password) {
    const gate = page.locator(".family-invite-form").filter({ hasText: "Подтвердите пароль, чтобы открыть оплату и чеки." });
    await gate.getByLabel("Пароль", { exact: true }).fill(password);
    await gate.getByRole("button", { name: "Подтвердить", exact: true }).click();
    await expect(gate).toHaveCount(0);
  }
  await unlock(owner.page, owner.password);
  await expect(queue.getByText("Чеков на проверку нет.")).toBeVisible();
  await queue.getByRole("button", { name: "Обновить", exact: true }).click();
  const emptyUpload = await press(parentMenu, "Отправить чек", /Выберите ребёнка и преподавателя/);
  const target = `${student.user.display_name} · ${owner.user.display_name}`;
  const draft = await press(emptyUpload, target, /Сколько занятий оплачено/);
  await press(draft, "Отменить", /Форма отправки закрыта/);
  const selection = await send(parentID, "/receipt", /Выберите ребёнка/);
  await press(selection, target, /Сколько занятий оплачено/);
  await send(parentID, "1001", /от 1 до 1000/);
  await send(parentID, "2", /3001,00 ₽/);
  await send(parentID, { document: { file_id: "not-a-receipt", mime_type: "application/pdf", file_size: 100 } }, /PNG или JPEG/);
  await fixture("/file", { id: "buttons-png", extension: "png", base64: png.toString("base64"), fail_once: true });
  const preflight = await send(parentID, { document: {
    file_id: "buttons-png", mime_type: "image/png", file_size: png.length, file_name: "чек.png",
  } }, /Занятий: 2\. Сумма: 3001,00 ₽/);
  await expect(queue.getByText("Чеков на проверку нет.")).toBeVisible();
  const retry = await press(preflight, "Подтвердить отправку", /Не удалось загрузить изображение/);
  const sent = await press(retry, "Повторить отправку", /Чек отправлен преподавателю/);
  await press(preflight, "Подтвердить отправку", /Чек отправлен преподавателю/);
  await owner.page.bringToFront();
  await expect(queue.getByRole("heading", { name: student.user.display_name })).toHaveCount(1);
  const paymentAlert = await receive(ownerID, sent.message_id - 3,
    message => /Новый чек/.test(message.text), 45_000);
  await open(owner.page, paymentAlert, "Открыть в Репете", "/family");
  await expect(queue.getByRole("heading", { name: student.user.display_name })).toHaveCount(1);
  await expect(queue.getByText(/Занятий 2/)).toBeVisible();
  if (process.env.REPET_QA_BUTTONS_DIR) {
    await owner.page.screenshot({ path: join(process.env.REPET_QA_BUTTONS_DIR, "receipt-queue.png") });
  }

  await open(parent.page, sent, "Открыть семейный кабинет", "/family");
  await parent.page.getByRole("link", { name: "Кабинет ребёнка", exact: true }).click();
  await parent.page.getByRole("button", { name: "Оплата", exact: true }).click();
  await unlock(parent.page, parent.password);
  const billing = parent.page.locator("#billing");
  await expect(billing.getByText("На проверке", { exact: true })).toBeVisible();
  await expect(billing.getByText("0 зан.", { exact: true })).toBeVisible();

  const receiptReview = owner.page.getByRole("dialog", { name: "Проверка оплаты" });
  await queue.getByRole("button", { name: "Проверить чек" }).click();
  const [download] = await Promise.all([owner.page.waitForEvent("download"), receiptReview.getByRole("link", { name: "Скачать чек" }).click()]);
  const downloaded = await readFile(await download.path());
  assert.equal(download.suggestedFilename(), "Чек.png");
  assert.deepEqual(downloaded.subarray(0, 8), png.subarray(0, 8));
  await receiptReview.getByLabel("Фактически поступило, ₽").fill("3001");
  await receiptReview.getByLabel("Зачислить занятий").fill("2");
  owner.page.once("dialog", dialog => dialog.dismiss());
  await receiptReview.getByRole("button", { name: "Подтвердить оплату" }).click();
  await expect(queue.getByRole("heading", { name: student.user.display_name })).toHaveCount(1);
  owner.page.once("dialog", dialog => dialog.accept());
  await receiptReview.getByRole("button", { name: "Подтвердить оплату" }).click();
  await expect(queue.getByText("Оплата подтверждена. Баланс обновлён.")).toBeVisible();
  await parent.page.bringToFront();
  await expect(billing.getByText("Подтверждён", { exact: true })).toBeVisible();
  await expect(billing.getByText("2 зан.", { exact: true })).toBeVisible();
  if (process.env.REPET_QA_BUTTONS_DIR) {
    await parent.page.screenshot({ path: join(process.env.REPET_QA_BUTTONS_DIR, "receipt-confirmed-mobile.png"), fullPage: true });
  }
  t.diagnostic("Чек из Telegram дошёл в браузер один раз. Проверены отмена, неверный формат, повтор отправки, скачивание PNG, подтверждение и баланс 2.");

  await billing.getByRole("spinbutton", { name: "Количество занятий" }).fill("3");
  await billing.locator('input[type="file"]').setInputFiles({ name: "web-receipt.jpg", mimeType: "image/jpeg", buffer: jpg });
  await billing.getByRole("button", { name: "Отправить чек на проверку" }).click();
  await expect(billing.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  const websiteAlert = await receive(ownerID, paymentAlert.message_id,
    message => /Новый чек/.test(message.text), 45_000);
  await open(owner.page, websiteAlert, "Открыть в Репете", "/family");
  await expect(queue.getByText(/Занятий 3/)).toBeVisible();
  await queue.getByRole("button", { name: "Проверить чек" }).click();
  owner.page.once("dialog", dialog => dialog.accept());
  await receiptReview.getByLabel("Причина расхождения или отказа").fill("Платёж не найден");
  await receiptReview.getByRole("button", { name: "Отклонить чек" }).click();
  await expect(queue.getByText("Чек отклонён.")).toBeVisible();
  await billing.getByRole("button", { name: "Обновить", exact: true }).click();
  await expect(billing.getByText("Отклонён", { exact: true })).toBeVisible();
  await expect(billing.getByText("2 зан.", { exact: true })).toBeVisible();
  await open(parent.page, parentMenu, "Семейный кабинет", "/family");
  t.diagnostic("Чек JPEG с сайта вызвал уведомление в Telegram. После отклонения в обеих веб-ролях виден итог, баланс остался 2.");

  await press(await press(parentMenu, "Отправить чек", /Выберите ребёнка/), target, /Сколько занятий оплачено/);
  await send(parentID, "1", /1500,50 ₽/);
  await fixture("/file", { id: "buttons-photo", extension: "jpg", base64: jpg.toString("base64") });
  const photoConfirmation = await send(parentID, { photo: [
    { file_id: "buttons-photo", file_size: jpg.length },
    { file_id: "oversized-photo", file_size: 700_000 },
  ] }, /Занятий: 1\. Сумма: 1500,50 ₽/);
  await press(photoConfirmation, "Подтвердить отправку", /Чек отправлен преподавателю/);
  const photoAlert = await receive(ownerID, websiteAlert.message_id, message => /Новый чек/.test(message.text), 45_000);
  await open(owner.page, photoAlert, "Открыть в Репете", "/family");
  await queue.getByRole("button", { name: "Проверить чек" }).click();
  const [photoDownload] = await Promise.all([owner.page.waitForEvent("download"), receiptReview.getByRole("link", { name: "Скачать чек" }).click()]);
  assert.equal(photoDownload.suggestedFilename(), "Чек.jpg");
  owner.page.once("dialog", dialog => dialog.accept());
  await receiptReview.getByLabel("Причина расхождения или отказа").fill("Платёж не найден");
  await receiptReview.getByRole("button", { name: "Отклонить чек" }).click();
  await expect(queue.getByText("Чек отклонён.")).toBeVisible();
  t.diagnostic("Проверена загрузка JPEG как фотографии в Telegram. После слишком крупной версии бот взял меньшую, а сайт скачал чек как JPG.");

  const chatInvitation = await send(otherID, `/invite ${parent.user.email} | ${parent.user.display_name}`, /Передайте эту ссылку ученику/, undefined, false);
  const inviteURL = new URL(chatInvitation.text.split(/\s+/).find(part => part.startsWith(`${origin.origin}/invite/`)));
  await api(parent.api, "POST", `invitations/${inviteURL.pathname.split("/").at(-1)}/accept`, {}, 201);
  await parent.page.goto("/messages");
  await parent.page.getByRole("button", { name: "Отправить чек", exact: true }).click();
  const receiptDialog = parent.page.getByRole("dialog", { name: "Отправить чек", exact: true });
  await expect(receiptDialog.getByLabel("За кого оплата")).toHaveValue(student.user.id);
  await expect(receiptDialog.getByLabel("Преподаватель")).toHaveValue(relation.id);
  await receiptDialog.getByRole("button", { name: "Закрыть окно", exact: true }).click();
  await parent.page.getByRole("button", { name: /Проверка Второй преподаватель/ }).click();
  await parent.page.getByRole("button", { name: "Добавить вложение", exact: true }).click();
  await parent.page.locator('.chat-file-picker input[type="file"]').setInputFiles({ name: "chat-receipt.png", mimeType: "image/png", buffer: png });
  await parent.page.getByRole("button", { name: "Отправить как чек", exact: true }).click();
  await expect(receiptDialog.getByText("chat-receipt.png", { exact: true })).toBeVisible();
  await receiptDialog.getByRole("button", { name: "Отправить чек на проверку", exact: true }).click();
  await expect(receiptDialog.getByText(/Чек уже отправлен/)).toBeVisible();
  await receiptDialog.getByRole("button", { name: "Закрыть окно", exact: true }).click();
  await parent.page.getByRole("button", { name: "Убрать вложение", exact: true }).click();
  await parent.page.getByRole("button", { name: "Добавить вложение", exact: true }).click();
  await parent.page.locator('.chat-file-picker input[type="file"]').setInputFiles({ name: "chat-receipt-new.png", mimeType: "image/png", buffer: chatPNG });
  await parent.page.getByRole("button", { name: "Отправить как чек", exact: true }).click();
  await expect(receiptDialog.getByText("chat-receipt-new.png", { exact: true })).toBeVisible();
  await receiptDialog.getByRole("button", { name: "Отправить чек на проверку", exact: true }).click();
  await expect(receiptDialog.getByText("Чек отправлен преподавателю на проверку.")).toBeVisible();
  await receiptDialog.getByRole("button", { name: "Готово", exact: true }).click();
  await expect(parent.page.getByRole("button", { name: "Отправить как чек", exact: true })).toHaveCount(0);
  const chatAlert = await receive(ownerID, photoAlert.message_id, message => /Новый чек/.test(message.text), 45_000);
  await open(owner.page, chatAlert, "Открыть в Репете", "/family");
  await expect(queue.getByText(/Занятий 1 ·/)).toBeVisible();
  t.diagnostic("Из раздела «Сообщения» открывается форма. Кнопка «Отправить как чек» добавила PNG из вложения в ту же очередь после приглашения из Telegram.");

  const beforeApplication = (await fixture("/state")).messages.length;
  const applicationHelp = await send(parentID, "/apply", /Условия|редакци/);
  const noticeRevision = applicationHelp.text.match(/согласен ([^\s]+)/)?.[1];
  assert.ok(noticeRevision, "the bot includes the notice revision in its application instructions");
  await send(parentID, `/apply Заявитель проверки | qa-lesson@example.test | школа | 7 | - | согласен ${noticeRevision}`, /Заявка сохранена/);
  const application = await receive(ownerID, beforeApplication, message => keyboard(message).some(item => item.text === "Связался"), 45_000);
  await open(owner.page, application, "Открыть заявки на сайте", "/dashboard");
  const inbox = owner.page.locator("#tutor-applications");
  await expect(inbox.getByText("Заявитель проверки", { exact: true })).toBeVisible();
  for (const [label, status] of [["Связался", "contacted"], ["Записал", "booked"]]) {
    await press(application, label);
    await expect.poll(async () => (await api(owner.api, "GET", "tutor-applications")).applications
      .find(item => item.name === "Заявитель проверки")?.status).toBe(status);
  }
  await open(student.page, roles, "Записаться на занятия", "/");
  await student.page.locator("#pricing").getByRole("button", { name: "Записаться бесплатно" }).click();
  const applicationForm = student.page.locator("#tutor-application");
  await applicationForm.getByLabel("Как к вам обращаться").fill("Заявка с сайта");
  await applicationForm.getByLabel("Телефон, email или @ник в Telegram").fill("qa-buttons-web@example.test");
  await applicationForm.getByRole("radio").first().check();
  await applicationForm.getByRole("checkbox").check();
  await applicationForm.getByRole("button", { name: "Записаться на бесплатный пробный урок" }).click();
  await expect(applicationForm.getByRole("heading", { name: "Заявка принята" })).toBeVisible();
  await applicationForm.getByRole("button", { name: "Готово", exact: true }).click();
  const webApplication = await receive(ownerID, application.message_id, message => keyboard(message).some(item => item.text === "Связался"), 45_000);
  await open(owner.page, webApplication, "Открыть заявки на сайте", "/dashboard");
  await inbox.getByRole("button", { name: "Обновить", exact: true }).click();
  await inbox.getByLabel("Статус заявки Заявка с сайта", { exact: true }).selectOption("booked");
  await expect(inbox.getByLabel("Статус заявки Заявка с сайта", { exact: true })).toHaveValue("booked");
  await send(ownerID, "/applications", /Заявка с сайта · Записан/);
  await open(other.page, otherMenu, "Настройки уведомлений", "/settings");
  await other.page.locator("#telegram").getByRole("button", { name: "Отключить Telegram", exact: true }).click();
  await expect(other.page.locator("#telegram").getByRole("button", { name: "Подключить Telegram", exact: true })).toBeVisible();
  await send(otherID, "/menu", /Выберите роль/);
  await send(otherID, "/cards", /Доступ к этой операции/);
  t.diagnostic("Проверены ссылка заявки, обе кнопки смены статуса и отзыв доступа в Telegram после отключения.");
  t.diagnostic(`Кнопки Telegram (${pressed.size} уникальных подписей): ${[...pressed].join(", ")}.`);
});
