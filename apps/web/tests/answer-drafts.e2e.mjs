import { test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";

const { chromium, expect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
const baseURL = process.env.REPET_E2E_URL || "http://127.0.0.1:3212";
const [student, peer, assignmentID, lessonID, versionID, runID, exerciseID, attemptID] = Array.from({ length: 8 }, () => crypto.randomUUID());
const time = new Date().toISOString();
const prefix = "repet:answer-draft:v1:";

async function fixture(t, handle) {
  const browser = await chromium.launch({ headless: true, ...(process.env.REPET_CHROME_PATH ? { executablePath: process.env.REPET_CHROME_PATH } : {}) });
  t.after(() => browser.close());
  const context = await browser.newContext({ baseURL });
  await context.addCookies([{ name: "repet_session", value: "browser-fixture", url: baseURL }]);
  const identity = { id: student, sessionExpired: false };
  await context.route("**/api/v1/**", async route => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    const reply = (json, status = 200) => route.fulfill({ json, status });
    if (identity.sessionExpired) return reply({ error: { code: "unauthorized" } }, 401);
    if (pathname === "/api/v1/dashboard") return reply({ user: { id: identity.id, display_name: "Ученик", role: "student", timezone: "UTC" }, notifications: [], conversations: [], assignments: [], relations: [], lessons: [] });
    if (pathname === "/api/v1/notifications") return reply({ notifications: [] });
    if (pathname === "/api/v1/auth/logout") return reply({ status: "ok" });
    return handle({ pathname, request, reply, identity });
  });
  return { page: await context.newPage(), identity };
}

test("the task list confirms a submitted answer after refreshing the assignment", { timeout: 60_000 }, async t => {
  const path = `/api/v1/assignments/${assignmentID}`;
  let assignment = {
    id: assignmentID, student_id: student, kind: "text", title: "Задание со страницы списка",
    status: "assigned", due_at: time, submission_revision: 0, answer: "", body: "Дайте письменный ответ.",
  };
  const { page } = await fixture(t, ({ pathname, request, reply }) => {
    if (pathname === "/api/v1/assignments") return reply({ assignments: [assignment], has_more: false, next_offset: 0 });
    if (pathname === path) return reply(assignment);
    if (pathname === `${path}/submit`) {
      assignment = { ...assignment, status: "submitted", submission_revision: 1, answer: request.postDataJSON().answer };
      return reply(assignment);
    }
    return reply({}, 404);
  });

  await page.goto("/tasks");
  const row = page.getByRole("button", { name: /Задание со страницы списка/ });
  const work = page.locator("#task-work");
  const send = work.getByRole("button", { name: "Отправить на проверку", exact: true });
  const confirmation = work.getByRole("status").filter({ hasText: "Работа отправлена преподавателю" });
  await row.click();
  await work.getByLabel("Ответ", { exact: true }).fill("Письменный ответ ученика");
  await send.click();
  await expect(row).toContainText("На проверке");
  await expect(confirmation).toBeVisible();
  await expect(send).toHaveCount(0);

  await page.reload();
  await row.click();
  await expect(confirmation).toBeVisible();
  await expect(work.locator("textarea")).toHaveValue("Письменный ответ ученика");
});

for (const path of ["/dashboard", "/messages"]) {
  test(`session expiration clears private workspace state on ${path}`, { timeout: 60000 }, async t => {
    const { page, identity } = await fixture(t, ({ pathname, reply }) => {
      if (pathname === "/api/v1/pages/messages") return reply({ conversations: [] });
      if (pathname === "/api/v1/messages/conversations") {
        return reply({ list_version: "initial", conversations: [], notification_summary: { unread: 0, version: "" } });
      }
      return reply({}, 404);
    });
    const accountKey = "repet:answer-draft-account:v1";
    const draftKey = `${prefix}${student}:fixture`;
    await page.goto(path);
    await expect(page.getByRole("link", { name: "Профиль: Ученик" })).toBeVisible();
    await page.evaluate(key => localStorage.setItem(key, "Черновик ученика"), draftKey);

    identity.sessionExpired = true;
    await expect(page.getByRole("link", { name: "Войти заново" })).toBeVisible({ timeout: 35000 });
    await expect(page.getByRole("link", { name: "Профиль: Ученик" })).toHaveCount(0);
    assert.deepEqual(await page.evaluate(keys => keys.map(key => localStorage.getItem(key)), [accountKey, draftKey]), [null, null]);
  });
}

test("learner exercise restores a failed send across reload without recording a second attempt", { timeout: 90000 }, async t => {
  const exercise = { id: exerciseID, kind: "numeric", prompt: "2 + 2", options: [], difficulty: 1, position: 0 };
  const version = { id: versionID, number: 1, title: "Практика", exercises: [exercise], created_at: time, published_at: time };
  const run = { id: runID, lesson_id: lessonID, version_id: versionID, assignment_id: assignmentID, number: 1, mode: "practice", player_step: `exercise:${exerciseID}`, theory_seen: true, example_seen: false, status: "in_progress", started_at: time, completed_at: null, elapsed_seconds: 0, total_exercises: 1, pending_review: 0, incorrect_attempts: 0 };
  const writes = [], attempts = new Map();
  function state(answers) {
    return { version, answers, hints: [], attempt: { ...run, answered_exercises: answers.length, correct_exercises: answers.length } };
  }
  const { page } = await fixture(t, ({ pathname, request, reply }) => {
    const path = `/api/v1/assignments/${assignmentID}`;
    if (pathname === path) return reply({ kind: "material" });
    // Reopening from the original base state must replay the old nonce even if the POST already committed.
    if (pathname === `${path}/learning-results`) return reply({ assignment: { id: assignmentID, title: version.title, due_at: time, material: { mode: "practice", lesson_id: lessonID } }, version, state: state([]), history: { items: [], total: 0, limit: 20, offset: 0 } });
    if (pathname.endsWith(`/learning-attempts/${runID}`)) return reply(state([...attempts.values()]));
    if (pathname.endsWith(`/exercises/${exerciseID}/attempts`)) {
      const payload = request.postDataJSON();
      writes.push(payload);
      const result = { id: attemptID, exercise_id: exerciseID, version_id: versionID, version: 1, student_id: student, student_name: "Ученик", kind: "numeric", prompt: exercise.prompt, answer: payload.answer, status: "correct", feedback: "", created_at: time, reviewed_at: null, learning_attempt_id: runID, attempt_number: attempts.size + 1, hints_used: 0, elapsed_seconds: 0 };
      if (!attempts.has(payload.request_id)) attempts.set(payload.request_id, result);
      if (writes.length === 1) return reply({ error: { message: "Response lost" } }, 503);
      return reply({ attempt: attempts.get(payload.request_id), progress: null }, 201);
    }
    return reply({}, 404);
  });

  await page.goto(`/tasks/${assignmentID}`);
  const input = page.getByRole("textbox", { name: "Число или дробь" });
  const check = page.getByRole("button", { name: "Проверить ответ", exact: true });
  await input.fill("4");
  await check.click();
  await expect(page.locator(".engine-error")).toContainText("Не удалось отправить");
  await page.reload();
  await expect(input).toHaveValue("4");
  await check.click();
  await expect(page.locator(".engine-status")).toHaveText("Верно");
  await expect(page.getByText("Ответ сохранён. Не удалось обновить прогресс.", { exact: false })).toBeVisible();
  await expect(check).toBeDisabled();
  await page.getByRole("button", { name: "Обновить прогресс", exact: true }).click();
  await expect(page.getByRole("button", { name: "Обновить прогресс", exact: true })).toHaveCount(0);
  assert.equal(writes.length, 2);
  assert.deepEqual(writes[0], writes[1]);
  assert.equal(attempts.size, 1);
  assert.equal(await page.evaluate(prefix => Object.keys(localStorage).filter(k => k.startsWith(prefix)).length, prefix), 0);
});

test("text drafts follow the assignment revision and clear on account change or logout", { timeout: 90000 }, async t => {
  let status = "assigned", revision = 0, serverAnswer = "", writes = 0, failNextRead = false;
  const { page, identity } = await fixture(t, ({ pathname, request, reply, identity }) => {
    const path = `/api/v1/assignments/${assignmentID}`;
    const assignment = { id: assignmentID, student_id: identity.id, kind: "text", title: "Письменное задание", body: "Объясните решение.", status, answer: serverAnswer, submission_revision: revision, feedback: "", max_score: 100, due_at: time };
    if (pathname === "/api/v1/assignments") return reply({ assignments: [assignment], has_more: false });
    if (pathname === path) {
      if (failNextRead) { failNextRead = false; return reply({}, 503); }
      return reply(assignment);
    }
    if (pathname === `${path}/submit`) {
      assert.equal(request.postDataJSON().expected_submission_revision, revision);
      writes++;
      serverAnswer = request.postDataJSON().answer.trim();
      status = "submitted";
      revision++;
      failNextRead = true;
      return reply({ error: { message: "Response lost" } }, 503);
    }
    return reply({}, 404);
  });
  const detail = `/tasks/${assignmentID}`;
  const input = page.getByRole("textbox", { name: "Ответ", exact: true });
  const send = page.getByRole("button", { name: "Отправить на проверку", exact: true });
  await page.goto("/tasks");
  await page.getByRole("button", { name: /Письменное задание/ }).click();
  await input.fill("Черновик первого ученика");
  await page.goto(detail);
  await expect(input).toHaveValue("Черновик первого ученика");

  identity.id = peer;
  await page.reload();
  await expect(input).toBeEnabled();
  await expect(input).toHaveValue("");
  await input.fill("Черновик другого ученика");
  identity.id = student;
  await page.reload();
  await expect(input).toBeEnabled();
  await expect(input).toHaveValue("");
  await input.fill("Новый ответ первого ученика");
  await send.click();
  await expect(page.locator(".material-error[role=alert]")).toContainText("Не удалось выполнить запрос");
  await send.click();
  await expect(page.getByText("Работа отправлена преподавателю", { exact: true })).toBeVisible();
  assert.equal(writes, 1);

  status = "revision";
  await page.reload();
  await input.fill("Устаревшая доработка");
  revision++;
  serverAnswer = "Более новая работа";
  await page.reload();
  await expect(input).toBeEnabled();
  await expect(input).toHaveValue("Более новая работа");
  await page.goto("/settings");
  await page.getByRole("button", { name: "Выйти", exact: true }).click();
  await expect(page).toHaveURL(/\/login$/);
  assert.deepEqual(await page.evaluate(prefix => Object.keys(localStorage).filter(k => k.startsWith(prefix)), prefix), []);
});

test("a retry recognizes a normalized photo after the first response was lost", { timeout: 90000 }, async t => {
  const normalized = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQjvYAAAFrAMdLVAAvAAAAAElFTkSuQmCC", "base64");
  const source = Buffer.concat([normalized, Buffer.from("Original image data")]);
  const photo = {
    id: crypto.randomUUID(), purpose: "submission", filename: "Решение.png", content_type: "image/png", size: normalized.length,
    sha256: createHash("sha256").update(normalized).digest("hex"),
    source_sha256: createHash("sha256").update(source).digest("hex"),
  };
  const path = `/api/v1/assignments/${assignmentID}`;
  let writes = 0, failRead = false;
  const { page } = await fixture(t, ({ pathname, request, reply }) => {
    if (pathname === `${path}/submit`) {
      assert.match(request.postData(), /"expected_submission_revision":0/);
      writes++;
      failRead = true;
      return reply({ error: { message: "Response lost" } }, 503);
    }
    if (pathname === path) {
      if (failRead) { failRead = false; return reply({}, 503); }
      return reply({
        id: assignmentID, student_id: student, kind: "text", title: "Фото решения", body: "Прикрепите фото решения.",
        status: writes ? "submitted" : "assigned", answer: "", submission_revision: writes, feedback: "", max_score: 100,
        due_at: time, files: writes ? [photo] : [],
      });
    }
    return reply({}, 404);
  });
  await page.goto(`/tasks/${assignmentID}`);
  const filePicker = page.getByLabel("Прикрепить фото или PDF");
  await expect(filePicker).toBeEnabled();
  await filePicker.setInputFiles({ name: photo.filename, mimeType: "image/png", buffer: source });
  const send = page.getByRole("button", { name: "Отправить на проверку", exact: true });
  await send.click();
  await expect(page.locator(".material-error[role=alert]")).toBeVisible();
  await send.click();
  await expect(page.getByText("Работа отправлена преподавателю", { exact: true })).toBeVisible();
  assert.equal(writes, 1);
});
