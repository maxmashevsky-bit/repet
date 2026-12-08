import assert from "node:assert/strict";
import { createRequire } from "node:module";
import test from "node:test";
import { registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;
const mode = process.env.REPET_CSP_EXPECT_MODE ?? "report-only";
const accountKey = "repet:answer-draft-account:v1";
const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQjvYAAAFrAMdLVAAvAAAAAElFTkSuQmCC";

async function post(api, path, data) {
  const response = await api.post(path, { data });
  assert.equal(response.status(), 201, path);
  return response.json();
}

test("workspace CSP permits its resources and account changes clear drafts across tabs", { skip: !baseURL, timeout: 120_000 }, async t => {
  const { chromium, expect: baseExpect, request } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const expect = baseExpect.configure({ timeout: 15_000 });
  const browser = await chromium.launch({ headless: true, ...(process.env.REPET_CHROME_PATH ? { executablePath: process.env.REPET_CHROME_PATH } : {}) });
  const tutorApi = await request.newContext({ baseURL });
  const studentApi = await request.newContext({ baseURL });
  t.after(() => Promise.all([browser.close(), tutorApi.dispose(), studentApi.dispose()]));

  const id = crypto.randomUUID();
  const password = "FixtureSecurity123!";
  const tutor = (await registerFixture(tutorApi, baseURL, {
    email: `csp-tutor-${id}@example.test`, display_name: "Преподаватель CSP", password, role: "tutor", accept_terms: true,
  })).user;
  const student = (await registerFixture(studentApi, baseURL, {
    email: `csp-student-${id}@example.test`, display_name: "Ученик CSP", password, role: "student", accept_terms: true,
  })).user;
  const invitation = await post(tutorApi, "/api/v1/invitations", { student_email: student.email });
  await post(studentApi, `/api/v1/invitations/${invitation.token}/accept`, {});
  const { conversations } = await (await tutorApi.get("/api/v1/dashboard?include=conversations")).json();
  const conversationPath = `/api/v1/messages/conversations/${conversations[0].id}/files`;
  const course = await post(tutorApi, "/api/v1/catalog/courses", {
    title: "Демонстрация CSP", description: "", track: "school", grade_min: 5, grade_max: 7, difficulty: 1, visibility: "linked_students",
  });
  const topic = await post(tutorApi, `/api/v1/catalog/courses/${course.id}/topics`, { title: "Сложение", position: 0 });
  const html = await post(tutorApi, "/api/v1/html-lessons", {
    request_id: crypto.randomUUID(), course_id: course.id, topic_id: topic.id, title: "Проверка интерактивного урока",
    summary: "", track: "school", grade_min: 5, grade_max: 7, difficulty: 1, filename: "counter.html", rights_status: "own",
    source: "<!doctype html><html><head><meta charset=utf-8><title>Счётчик</title></head><body><button id=counter>0</button><script>const button = document.querySelector('#counter'); button.addEventListener('click', () => { button.textContent = String(Number(button.textContent) + 1); });</script></body></html>",
  });

  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  await context.addInitScript(() => {
    window.workspacePolicyViolations = [];
    window.addEventListener("securitypolicyviolation", event => {
      window.workspacePolicyViolations.push({
        directive: event.effectiveDirective,
        blocked: event.blockedURI,
        source: event.sourceFile,
        document: event.documentURI,
        disposition: event.disposition,
      });
    });
  });
  const page = await context.newPage();
  const policyHeader = mode === "enforce" ? "content-security-policy" : "content-security-policy-report-only";
  const rootResponse = await page.goto(baseURL + "/");
  const rootPolicy = rootResponse.headers()[policyHeader];
  const nonce = rootPolicy?.match(/'nonce-([^']+)'/)?.[1];
  assert.ok(nonce, "document policy must contain a nonce");
  assert.match(rootPolicy, /frame-ancestors 'none'/);
  assert.doesNotMatch(rootPolicy, /'unsafe-eval'/);
  const framePolicy = page.locator('head meta[http-equiv="Content-Security-Policy"]');
  if (mode === "report-only") await expect(framePolicy).toHaveAttribute("content", /^frame-src /);
  assert.ok(await page.evaluate(key => [...document.scripts].some(script => script.nonce === key), nonce));
  const portrait = page.getByRole("img", { name: /репетитор по математике/ });
  await expect(portrait).toBeVisible();
  await expect.poll(() => portrait.evaluate(image => image.complete && image.naturalWidth > 0)).toBe(true);
  assert.deepEqual(await page.evaluate(() => window.workspacePolicyViolations), []);
  await page.evaluate(() => {
    const frame = document.createElement("iframe");
    frame.id = "blocked-frame-fixture";
    frame.src = "/readyz";
    document.body.append(frame);
  });
  await expect.poll(() => page.evaluate(() => window.workspacePolicyViolations)).toContainEqual(
    expect.objectContaining({ directive: "frame-src", disposition: "enforce" })
  );
  await page.locator("#blocked-frame-fixture").evaluate(frame => frame.remove());

  async function signIn(account) {
    const response = await page.goto(baseURL + "/login");
    assert.notEqual(response.headers()[policyHeader].match(/'nonce-([^']+)'/)[1], nonce);
    await page.getByLabel("Электронная почта", { exact: true }).fill(account.email);
    await page.getByLabel("Пароль", { exact: true }).fill(password);
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await expect(page).toHaveURL(baseURL + "/dashboard");
    await expect(page.getByRole("heading", { name: `Добрый день, ${account.display_name}!` })).toBeVisible();
  }

  await signIn(tutor);
  const upload = await page.evaluate(async ({ path, data }) => {
    const response = await fetch(path, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ filename: "pixel.png", data, request_id: crypto.randomUUID() }),
    });
    return { status: response.status, body: await response.json() };
  }, { path: conversationPath, data: pixel });
  assert.equal(upload.status, 201, upload.body.error?.code);
  const download = await page.evaluate(async path => {
    const response = await fetch(path);
    return [response.status, response.headers.get("Content-Type")];
  }, `${conversationPath}/${upload.body.id}`);
  assert.deepEqual(download, [200, "image/png"]);
  assert.deepEqual(await page.evaluate(() => window.workspacePolicyViolations), []);

  await page.goto(baseURL + `/tasks/library/html/${html.id}`);
  if (mode === "report-only") await expect(framePolicy).toHaveAttribute("content", /^frame-src /);
  const frame = page.locator(".html-lesson-frame");
  await expect(frame).toHaveAttribute("sandbox", "allow-scripts");
  const counter = frame.contentFrame().locator("#counter");
  await expect(counter).toHaveText("0");
  await counter.click();
  await expect(counter).toHaveText("1");
  assert.deepEqual(await page.evaluate(() => window.workspacePolicyViolations), []);

  const otherTab = await context.newPage();
  await otherTab.goto(baseURL + "/dashboard");
  await expect(otherTab.getByRole("heading", { name: "Добрый день, Преподаватель CSP!" })).toBeVisible();
  const tutorDraft = `repet:answer-draft:v1:${tutor.id}:fixture`;
  const studentDraft = `repet:answer-draft:v1:${student.id}:fixture`;
  await page.evaluate(key => {
    localStorage.setItem(key, "данные преподавателя");
    localStorage.setItem("unrelated-fixture", "keep");
  }, tutorDraft);

  await signIn(student);
  await expect(otherTab.getByRole("heading", { name: "Добрый день, Ученик CSP!" })).toBeVisible();
  assert.deepEqual(await page.evaluate(({ key, draft }) => [localStorage.getItem(key), localStorage.getItem(draft)], { key: accountKey, draft: tutorDraft }), [student.id, null]);
  await page.evaluate(key => localStorage.setItem(key, "данные ученика"), studentDraft);

  await page.goto(baseURL + "/settings");
  await page.getByRole("button", { name: "Выйти", exact: true }).click();
  await expect(page).toHaveURL(baseURL + "/login");
  await expect(otherTab).toHaveURL(/\/login\?returnTo=/);
  assert.deepEqual(await page.evaluate(({ key, draft }) => [
    localStorage.getItem(key), localStorage.getItem(draft), localStorage.getItem("unrelated-fixture"),
  ], { key: accountKey, draft: studentDraft }), [null, null, "keep"]);
});
