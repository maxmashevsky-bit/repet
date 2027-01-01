import assert from "node:assert/strict";
import { createRequire } from "node:module";
import test from "node:test";
import { confirmationLink, registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;
const ownerEmail = process.env.TUTOR_APPLICATION_OWNER_EMAIL;
const password = "JourneyBrowser123!";
const api = "/api/v1";

async function call(context, method, path, status, data, headers) {
  const response = await context.request.fetch(api + path, { method, data, headers });
  assert.equal(response.status(), status, `${method} ${path}`);
  if (status !== 204) return response.json();
}

test("release journey: an application becomes a verified student, lesson and family report", {
  skip: (!baseURL || !ownerEmail) && "Set the isolated E2E URL and tutor application owner",
  timeout: 180_000,
}, async t => {
  const { chromium, expect: baseExpect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = baseExpect.configure({ timeout: 12_000 });
  assert.match(ownerEmail, /^qa-[a-z0-9-]+@example\.test$/);
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());

  const teacher = await browser.newContext({ baseURL });
  const learner = await browser.newContext({ baseURL, timezoneId: "UTC", viewport: { width: 375, height: 900 }, isMobile: true, hasTouch: true });
  const guardian = await browser.newContext({ baseURL });
  const otherTeacher = await browser.newContext({ baseURL });
  const otherLearner = await browser.newContext({ baseURL });
  const teacherPage = await teacher.newPage();
  const learnerPage = await learner.newPage();
  const guardianPage = await guardian.newPage();
  const id = crypto.randomUUID();
  const learnerEmail = `journey-${id}@example.test`;
  const learnerName = `Александра Константинопольская ${id.slice(0, 8)}`;
  const guardianEmail = `journey-family-${id}@example.test`;
  const lessonTitle = "Сложение дробей на первом уроке";
  const taskTitle = "Как объяснить сложение дробей";
  const now = new Date();
  const lessonStart = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() + 1, 10));
  const lessonEnd = new Date(lessonStart.getTime() + 45 * 60_000);
  const taskDue = new Date(lessonStart.getTime() + 2 * 86_400_000);
  const startDay = lessonStart.toISOString().slice(0, 10);

  async function register(context, email, display_name, role = "student") {
    return (await registerFixture(context.request, baseURL, { email, display_name, role, password, accept_terms: true })).user;
  }

  const owner = await register(teacher, ownerEmail, "Преподаватель маршрута", "tutor");
  await register(otherTeacher, `journey-tutor-${id}@example.test`, "Второй преподаватель", "tutor");
  await register(guardian, guardianEmail, "Родитель маршрута");
  const outsider = await register(otherLearner, `journey-other-${id}@example.test`, "Другой ученик");

  await t.test("the free lesson application is stored once with current consent and assigned to its owner", async () => {
    const notice = await call(learner, "GET", "/tutor-applications/notice", 200);
    assert.equal(notice.mode, "inbox");
    assert.ok(notice.version);
    await learnerPage.goto("/#pricing");
    const pricing = learnerPage.locator("#pricing");
    await expect(pricing.getByText("Бесплатно", { exact: true })).toBeVisible();
    await pricing.getByRole("button", { name: "Записаться бесплатно" }).click();
    const form = learnerPage.getByRole("dialog", { name: "Бесплатный пробный урок" });
    await form.getByLabel("Как к вам обращаться").fill(learnerName);
    await form.getByLabel("Телефон, email или @ник в Telegram").fill(learnerEmail);
    await form.getByRole("radio").first().check();
    await form.getByRole("checkbox").check();
    await expect(form.getByRole("link", { name: "Условия обработки заявки" })).toHaveAttribute("href", notice.href);
    const [submission] = await Promise.all([
      learnerPage.waitForRequest(request => request.method() === "POST" && new URL(request.url()).pathname === api + "/tutor-applications"),
      form.getByRole("button", { name: "Записаться на бесплатный пробный урок" }).click(),
    ]);
    const payload = submission.postDataJSON();
    assert.equal(payload.consent_version, notice.version);
    assert.equal(payload.consent, true);
    await expect(learnerPage.getByRole("heading", { name: "Заявка принята" })).toBeVisible();
    await call(learner, "POST", "/tutor-applications", 201, payload, {
      Origin: baseURL,
      "Idempotency-Key": submission.headers()["idempotency-key"],
    });
    const inbox = await call(teacher, "GET", "/tutor-applications", 200);
    const matches = inbox.applications.filter(application => application.contact === learnerEmail);
    assert.equal(matches.length, 1);
    const [application] = matches;
    const foreign = await call(otherTeacher, "GET", "/tutor-applications", 200);
    assert.ok((foreign.applications ?? []).every(item => item.id !== application.id));
    await call(otherTeacher, "PATCH", `/tutor-applications/${application.id}`, 404, { status: "booked" }, { Origin: baseURL });

    await teacherPage.goto("/dashboard#tutor-applications");
    const status = teacherPage.getByLabel(`Статус заявки ${learnerName}`, { exact: true });
    await expect(status).toHaveValue("new");
    await status.selectOption("booked");
    await expect(status).toHaveValue("booked");
    await teacherPage.reload();
    await expect(status).toHaveValue("booked");
  });

  let learnerAccount;
  let relation;
  await t.test("the applicant verifies email in a separate tab and accepts the original invitation", async () => {
    const invitation = await call(teacher, "POST", "/invitations", 201, { student_email: learnerEmail });
    await learnerPage.goto(invitation.accept_url);
    await learnerPage.getByRole("link", { name: "Регистрация", exact: true }).click();
    await expect(learnerPage).toHaveURL(/\/register\?/);
    await learnerPage.getByLabel("Имя и фамилия", { exact: true }).fill(learnerName);
    await learnerPage.getByLabel("Электронная почта", { exact: true }).fill(learnerEmail);
    await learnerPage.getByLabel("Пароль", { exact: true }).fill(password);
    await learnerPage.getByRole("checkbox").check();
    await learnerPage.getByRole("button", { name: "Создать аккаунт", exact: true }).click();
    await expect(learnerPage.getByRole("heading", { name: "Подтвердите почту", exact: true })).toBeVisible();
    await call(learner, "GET", "/relations", 403);

    const emailPage = await learner.newPage();
    await emailPage.goto(await confirmationLink(baseURL, learnerEmail));
    await emailPage.getByRole("button", { name: "Подтвердить электронную почту", exact: true }).click();
    await expect(emailPage.getByRole("heading", { name: "Почта подтверждена", exact: true })).toBeVisible();
    await emailPage.getByRole("button", { name: "Вернуться к приглашению", exact: true }).click();
    await expect(emailPage).toHaveURL(new URL(invitation.accept_url, baseURL).href);
    assert.equal((await call(learner, "GET", "/relations", 200)).relations?.length ?? 0, 0);
    await emailPage.getByRole("button", { name: "Принять приглашение", exact: true }).click();
    await expect(emailPage).toHaveURL(baseURL + "/dashboard");
    const { relations } = await call(learner, "GET", "/relations", 200);
    assert.equal(relations.length, 1);
    assert.equal(relations[0].tutor_id, owner.id);
    assert.equal(relations[0].status, "active");
    learnerAccount = await call(learner, "GET", "/me", 200);
    [relation] = relations;
    await emailPage.close();
  });

  let calendarLesson;
  let assignment;
  let materialPath;
  let draftRevision;
  await t.test("the same learner sees the scheduled time and receives homework after the lesson", { skip: !relation }, async () => {
    await teacherPage.goto("/dashboard");
    await teacherPage.getByRole("link", { name: "Ученики и план", exact: true }).click();
    await teacherPage.getByRole("button", { name: "Добавить ученика", exact: true }).first().click();
    const card = teacherPage.getByRole("dialog");
    await card.getByLabel("Аккаунт ученика", { exact: true }).selectOption({ label: learnerName });
    const privateContact = "@private_journey_contact";
    await card.getByLabel("Контакт", { exact: true }).fill(privateContact);
    await card.getByRole("button", { name: "Сохранить ученика", exact: true }).click();
    await expect(card).toHaveCount(0);
    const plan = await call(teacher, "GET", "/tutor-planner", 200);
    assert.ok(plan.students.some(student => student.relation_id === relation.id && student.contact === privateContact));

    calendarLesson = await call(teacher, "POST", "/lessons", 201, {
      relation_id: relation.id, title: lessonTitle, starts_at: lessonStart.toISOString(), ends_at: lessonEnd.toISOString(),
    });
    const range = new URLSearchParams({ from: lessonStart.toISOString(), to: lessonEnd.toISOString() });
    const { lessons } = await call(learner, "GET", `/calendar/lessons?${range}`, 200);
    const learnerLesson = lessons.find(lesson => lesson.id === calendarLesson.id);
    assert.equal(Date.parse(learnerLesson.starts_at), lessonStart.getTime());
    assert.ok(!JSON.stringify(learnerLesson).includes(privateContact));
    await learnerPage.goto(`/calendar?view=day&date=${startDay}`);
    await expect(learnerPage.getByText(lessonTitle, { exact: true }).first()).toBeVisible();
    const workflow = `/lessons/${calendarLesson.id}/workflow`;
    await call(learner, "GET", workflow, 403);
    const started = await call(teacher, "PATCH", workflow, 200, { action: "start", revision: 0 });
    const finished = await call(teacher, "PATCH", workflow, 200, { action: "finish", revision: started.revision, free: true, expected_kind: "free", expected_kopecks: 0, expected_balance: started.balance });
    assert.equal(finished.status, "completed");
    assert.ok(Date.parse(finished.homework_due_at) > Date.parse(finished.finished_at));

    const course = await call(teacher, "POST", "/catalog/courses", 201, {
      title: taskTitle, track: "school", grade_min: 5, grade_max: 6, difficulty: 1, visibility: "linked_students",
    });
    const topic = await call(teacher, "POST", `/catalog/courses/${course.id}/topics`, 201, { title: "Дроби", position: 0 });
    const material = await call(teacher, "POST", `/catalog/courses/${course.id}/lessons`, 201, {
      topic_id: topic.id, title: taskTitle, summary: "Дроби с одинаковыми знаменателями.",
      content: "Сложите числители и сохраните знаменатель.", track: "school", grade_min: 5, grade_max: 6, difficulty: 1,
    });
    materialPath = `/catalog/lessons/${material.id}`;
    const exercise = await call(teacher, "POST", materialPath + "/exercises", 201, {
      expected_revision: material.draft_revision, request_nonce: crypto.randomUUID(), kind: "long_text",
      prompt: "Почему 1/4 + 2/4 = 3/4?", options: [], difficulty: 1, position: 0,
      answer_key: { answer: "", explanation: "Складываем числители." },
    });
    draftRevision = exercise.draft_revision;
    await call(teacher, "POST", `/catalog/courses/${course.id}/publish`, 200, {});
    await call(teacher, "POST", `/catalog/topics/${topic.id}/publish`, 200, {});
    await call(teacher, "POST", materialPath + "/publish", 200, { expected_revision: draftRevision });
    assignment = await call(teacher, "POST", "/assignments/material", 201, {
      request_id: crypto.randomUUID(), student_id: learnerAccount.id, lesson_id: material.id,
      calendar_lesson_id: calendarLesson.id, mode: "practice", due_at: taskDue.toISOString(),
    });
    const sent = await call(teacher, "PATCH", workflow, 200, { action: "homework_sent", revision: finished.revision });
    assert.equal(sent.homework_due_at, null);
    assert.ok(Date.parse(sent.homework_sent_at) < Date.parse(assignment.due_at));
    assert.equal(Date.parse(assignment.due_at), taskDue.getTime());
    assert.equal(assignment.material.calendar_lesson_id, calendarLesson.id);
    await call(otherTeacher, "GET", `/assignments/${assignment.id}`, 404);
    await call(otherLearner, "GET", `/assignments/${assignment.id}`, 404);
  });

  await t.test("the pupil recovers a draft, submits the pinned exercise once, and sees the review", { skip: !assignment }, async () => {
    await learnerPage.goto(`/tasks/${assignment.id}`);
    await learnerPage.getByRole("button", { name: "Начать выполнение", exact: true }).click();
    await learnerPage.getByRole("button", { name: "Продолжить", exact: true }).click();
    const original = learnerPage.getByText("Почему 1/4 + 2/4 = 3/4?", { exact: true });
    await expect(original).toBeVisible();
    const nextExercise = await call(teacher, "POST", materialPath + "/exercises", 201, {
      expected_revision: draftRevision, request_nonce: crypto.randomUUID(), kind: "numeric",
      prompt: "Сколько будет 2 + 3?", options: [], difficulty: 1, position: 1,
      answer_key: { answer: "5", explanation: "Пять." },
    });
    await call(teacher, "POST", materialPath + "/publish", 200, { expected_revision: nextExercise.draft_revision });

    const answer = learnerPage.getByRole("textbox", { name: "Развёрнутое решение", exact: true });
    const responseText = "Доли одинакового размера, поэтому складываем только числители.";
    await answer.fill(responseText);
    const send = learnerPage.getByRole("button", { name: "Отправить преподавателю", exact: true });
    const attempted = [];
    await learnerPage.route(url => /\/exercises\/[^/]+\/attempts$/.test(url.pathname), async route => {
      attempted.push(route.request().postDataJSON());
      await route.abort("connectionreset");
    }, { times: 1 });
    await send.click();
    await expect(learnerPage.locator(".engine-error")).toContainText("Не удалось");
    await learnerPage.reload();
    await expect(answer).toHaveValue(responseText);
    await expect(original).toBeVisible();
    await expect(learnerPage.getByText("Сколько будет 2 + 3?", { exact: true })).toHaveCount(0);
    const [retry] = await Promise.all([
      learnerPage.waitForRequest(request => request.method() === "POST" && /\/exercises\/[^/]+\/attempts$/.test(new URL(request.url()).pathname)),
      send.click(),
    ]);
    assert.deepEqual(retry.postDataJSON(), attempted[0]);
    await expect(learnerPage.locator(".engine-status")).toContainText("Требует проверки");
    await learnerPage.getByRole("button", { name: "Завершить урок", exact: true }).click();
    await expect(learnerPage.getByRole("heading", { name: "Урок завершён", exact: true })).toBeVisible();
    const result = await call(teacher, "GET", `/assignments/${assignment.id}/learning-results`, 200);
    assert.equal(result.version.id, assignment.material.version_id);
    assert.equal(result.exercise_stats[0].attempts, 1);
    await call(learner, "POST", new URL(retry.url()).pathname.slice(api.length), 201, attempted[0]);
    const replayed = await call(teacher, "GET", `/assignments/${assignment.id}/learning-results`, 200);
    assert.equal(replayed.exercise_stats[0].attempts, 1);
    const pending = await call(learner, "GET", `/learning-analytics/${learnerAccount.id}`, 200);
    assert.equal(pending.summary.pending, 1);
    assert.equal(pending.summary.graded, 0);

    await teacherPage.goto(`/tasks/${assignment.id}`);
    await teacherPage.locator(".assignment-manual-review").getByRole("combobox").selectOption("incorrect");
    await teacherPage.getByLabel("Комментарий к решению", { exact: true }).fill("Уточните, почему знаменатель остаётся прежним.");
    await teacherPage.getByRole("button", { name: "Сохранить проверку", exact: true }).click();
    await expect(teacherPage.getByText("Уточните, почему знаменатель остаётся прежним.", { exact: true })).toBeVisible();
    await learnerPage.reload();
    await expect(learnerPage.getByText("Уточните, почему знаменатель остаётся прежним.", { exact: true })).toBeVisible();
    const graded = await call(learner, "GET", `/learning-analytics/${learnerAccount.id}`, 200);
    assert.equal(graded.summary.pending, 0);
    assert.equal(graded.summary.graded, 1);
    assert.equal(graded.summary.accuracy, 0);

    const later = new Date(taskDue.getTime() + 86_400_000).toISOString().slice(0, 16);
    await teacherPage.getByLabel("Новый срок сдачи", { exact: true }).fill(later);
    await teacherPage.getByRole("button", { name: "Отправить на повторение", exact: true }).click();
    await expect(teacherPage).not.toHaveURL(baseURL + `/tasks/${assignment.id}`);
    const repeatedPath = new URL(teacherPage.url()).pathname;
    const repeatedId = repeatedPath.split("/").at(-1);
    const repeated = await call(learner, "GET", `/assignments/${repeatedId}/learning-results`, 200);
    assert.equal(repeated.assignment.material.repeat_of, assignment.id);
    assert.equal(repeated.version.id, assignment.material.version_id);
    await learnerPage.goto(repeatedPath);
    await learnerPage.getByRole("button", { name: "Начать выполнение", exact: true }).click();
    await learnerPage.getByRole("button", { name: "Продолжить", exact: true }).click();
    await expect(original).toBeVisible();
    await answer.fill("Знаменатель показывает размер доли, а числитель — сколько таких долей.");
    await send.click();
    await expect(learnerPage.locator(".engine-status")).toContainText("Требует проверки");
    await learnerPage.getByRole("button", { name: "Завершить урок", exact: true }).click();
    await expect(learnerPage.getByRole("heading", { name: "Урок завершён", exact: true })).toBeVisible();
    const afterRepeat = await call(learner, "GET", `/learning-analytics/${learnerAccount.id}`, 200);
    assert.equal(afterRepeat.summary.pending, 1);
    assert.equal(afterRepeat.summary.graded, 1);
  });

  let conversation;
  const privateMessage = `Личное сообщение о дробях ${id.slice(0, 8)}`;
  await t.test("a private image arrives once and changes only the pupil's unread counter", { skip: !relation }, async () => {
    const conversations = await call(learner, "GET", "/messages/conversations", 200);
    [conversation] = conversations.conversations;
    await teacherPage.goto(`/messages?conversation=${conversation.id}`);
    const fileName = "Дроби.png";
    const image = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQjvYAAAFrAMdLVAAvAAAAAElFTkSuQmCC", "base64");
    await teacherPage.getByRole("textbox", { name: "Сообщение", exact: true }).fill(privateMessage);
    await teacherPage.getByRole("button", { name: "Добавить вложение", exact: true }).click();
    await teacherPage.getByLabel("Файл", { exact: true }).setInputFiles({ name: fileName, mimeType: "image/png", buffer: image });
    await expect(teacherPage.locator(".chat-selected-attachment")).toContainText(fileName);
    await teacherPage.getByRole("button", { name: "Отправить сообщение", exact: true }).click();
    await expect(teacherPage.getByText(privateMessage, { exact: true })).toHaveCount(1);
    const unreadCount = async context => (await call(context, "GET", "/messages/conversations", 200)).conversations
      .find(item => item.id === conversation.id)?.unread_count;
    await expect.poll(() => unreadCount(learner)).toBe(1);
    assert.equal(await unreadCount(teacher), 0);
    assert.equal(await unreadCount(otherLearner), undefined);
    await learnerPage.goto(`/messages?conversation=${conversation.id}`);
    await expect(learnerPage.locator(".message-feed").getByText(privateMessage, { exact: true })).toHaveCount(1);
    await expect(learnerPage.getByText(fileName, { exact: true })).toBeVisible();
    await learnerPage.bringToFront();
    await learnerPage.getByRole("textbox", { name: "Сообщение", exact: true }).focus();
    await expect.poll(() => unreadCount(learner)).toBe(0);
  });

  await t.test("the guardian sees only the approved report until revoked; switching users clears the workspace", { skip: !assignment || !conversation }, async () => {
    await learnerPage.goto("/settings");
    await learnerPage.getByRole("link", { name: "Семья", exact: true }).click();
    await learnerPage.getByRole("textbox", { name: "Email родителя", exact: true }).fill(guardianEmail);
    await learnerPage.getByRole("checkbox", { name: "Разрешаю просмотр моего расписания, заданий и учебных результатов.", exact: true }).check();
    await learnerPage.getByRole("button", { name: "Создать приглашение", exact: true }).click();
    const familyLink = await learnerPage.getByRole("textbox", { name: "Личная ссылка для родителя", exact: true }).inputValue();
    await guardianPage.goto(familyLink);
    await guardianPage.getByRole("checkbox", { name: "Подтверждаю родительскую связь и получение доступа к учебным данным.", exact: true }).check();
    await guardianPage.getByRole("button", { name: "Подтвердить доступ", exact: true }).click();
    const reportPath = `/family/children/${learnerAccount.id}`;
    await expect(guardianPage).toHaveURL(baseURL + `/family/${learnerAccount.id}`);
    await guardianPage.getByRole("button", { name: "Задания", exact: true }).click();
    await expect(guardianPage.locator(".family-section")).toContainText(taskTitle);
    const report = await call(guardian, "GET", reportPath, 200);
    assert.ok(!JSON.stringify(report).includes(privateMessage));
    await call(guardian, "GET", `/messages/conversations/${conversation.id}`, 404);
    await call(otherLearner, "GET", reportPath, 404);

    await learnerPage.getByRole("button", { name: "Обновить связи", exact: true }).click();
    await expect(learnerPage.locator(".family-links")).toContainText("Доступ открыт");
    await learnerPage.getByRole("button", { name: "Отозвать доступ", exact: true }).click();
    await expect(learnerPage.locator(".family-links")).toContainText("Доступ отозван");
    await guardianPage.evaluate(() => window.dispatchEvent(new Event("focus")));
    await expect(guardianPage.locator('.family-child [role="alert"]')).toContainText("Нет разрешённого доступа к ребёнку.");
    await guardianPage.reload();
    await expect(guardianPage.locator('.family-child [role="alert"]')).toContainText("Нет разрешённого доступа к ребёнку.");

    await call(teacher, "POST", `/relations/${relation.id}/end`, 204);
    await call(teacher, "POST", "/lessons", 422, {
      relation_id: relation.id, title: "Закрытая связь", starts_at: lessonStart.toISOString(), ends_at: lessonEnd.toISOString(),
    });
    await learnerPage.goto("/settings");
    await learnerPage.getByRole("button", { name: "Выйти", exact: true }).click();
    await learnerPage.goto("/login");
    await learnerPage.getByLabel("Электронная почта", { exact: true }).fill(outsider.email);
    await learnerPage.getByLabel("Пароль", { exact: true }).fill(password);
    await learnerPage.getByRole("button", { name: "Войти", exact: true }).click();
    await expect(learnerPage).toHaveURL(baseURL + "/dashboard");
    assert.equal((await call(learner, "GET", "/me", 200)).id, outsider.id);
    await expect(learnerPage.getByText(taskTitle, { exact: true })).toHaveCount(0);
    await call(learner, "GET", `/assignments/${assignment.id}`, 404);
  });
});
