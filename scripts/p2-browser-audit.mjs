import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { createRequire } from "node:module";
import { mkdir, readFile, writeFile } from "node:fs/promises";
import { resolve, join } from "node:path";
import { registerFixture } from "../apps/web/tests/auth-fixtures.mjs";
import { prepareStudy, syntheticPDF } from "./p1-load-study.mjs";

const {chromium, firefox, webkit, request} = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright");
const seedOrigin = process.env.REPET_E2E_URL;
const origin = process.env.REPET_P2_URL || seedOrigin;
for (const value of [origin, seedOrigin]) {
  const url = new URL(value);
  assert.ok(url.protocol === "http:" && url.hostname === "127.0.0.1" && value === url.origin, "Use a dedicated loopback instance");
}
const output = resolve("tmp/p2");
const phase = process.env.REPET_P2_PHASE || "before";
const engine = process.env.REPET_P2_ENGINE || "chromium";
const run = process.env.REPET_P2_RUN;
assert.ok(["before", "after"].includes(phase) && ["chromium", "firefox", "webkit"].includes(engine));
assert.ok(!run || /^[a-z0-9-]+$/.test(run), "Use a simple label for the evidence directory");
const fixturePath = join(output, "fixture.json");
const screenshots = join(output, phase, run ? `${engine}-${run}` : engine);
const missing = "00000000-0000-4000-8000-000000000000";
const widths = [[320, 568], [360, 800], [390, 844], [430, 932], [768, 1024], [820, 1180],
  [1024, 768], [1180, 820], [1280, 800], [1440, 900], [1920, 1080], [844, 390]];

async function call(api, path, data, expected = 200) {
  const response = data === undefined ? await api.get(path) : await api.post(path, {data});
  assert.equal(response.status(), expected, `${path.split("/").slice(0, 4).join("/")} failed with HTTP ${response.status()}`);
  return response.json();
}

async function seed() {
  const identities = [["teacher", "Анна Сергеевна Лебедева"], ["student", "Михаил Александрович Орлов"], ["parent", "Елена Александровна Орлова"]];
  const actors = {};
  const clients = [];
  try {
    for (const [role, display_name] of identities) {
      const api = await request.newContext({baseURL: seedOrigin});
      clients.push(api);
      const result = await registerFixture(api, seedOrigin, {
        email: `p2-${role}-${randomUUID()}@example.test`, display_name, role: role === "teacher" ? "tutor" : "student",
        password: "LocalFixtureOnly123!", accept_terms: true,
      });
      actors[role] = {api, user: result.user, storageState: await api.storageState()};
    }
    const {teacher, student, parent} = actors;
    const invited = await call(teacher.api, "/api/v1/invitations", {student_email: student.user.email}, 201);
    await call(student.api, `/api/v1/invitations/${invited.token}/accept`, {}, 201);
    const relation = (await call(student.api, "/api/v1/relations")).relations[0];
    const time = Math.floor(Date.now() / 60_000) * 60_000;
    const at = hours => new Date(time + hours * 3_600_000).toISOString();
    for (const [title, start, end] of [["Повторение дробей и смешанных чисел", 1, 2],
      ["Решаем текстовые задачи с пропорциями", 1.5, 2.5], ["Тренировка перед контрольной", 24, 25]]) {
      await call(teacher.api, "/api/v1/lessons", {relation_id: relation.id, title, starts_at: at(start), ends_at: at(end)}, 201);
    }
    const makeTask = (title, hours) => call(teacher.api, "/api/v1/assignments", {
      student_id: student.user.id, title, subject: "Математика", topic: "Дроби",
      body: "Реши задачи. Запиши промежуточные вычисления и проверь ответ.", due_at: at(hours), max_score: 10,
    }, 201);
    const assignment = await makeTask("Дроби и смешанные числа", 16);
    const work = await makeTask("Решение на проверку", 40);
    await call(student.api, `/api/v1/assignments/${work.id}/submit`, {answer: "Сначала привёл дроби к общему знаменателю.", expected_submission_revision: work.submission_revision});
    const conversation = (await call(teacher.api, "/api/v1/messages/conversations")).conversations[0];
    const conversationURL = `/api/v1/messages/conversations/${conversation.id}`;
    await call(teacher.api, conversationURL, {body: "Привет! На следующем занятии повторим сложение дробей."}, 201);
    await call(student.api, conversationURL, {body: "Хорошо. Я сохранил решение, обсудим второй пример."}, 201);
    const guardian = await call(student.api, "/api/v1/family/invitations", {guardian_email: parent.user.email, confirm_share: true}, 201);
    const guardianToken = new URLSearchParams(new URL(guardian.accept_url, seedOrigin).hash.slice(1)).get("token");
    assert.ok(guardianToken, "The test invitation must have a fragment token");
    await call(parent.api, "/api/v1/family/invitations/accept", {token: guardianToken});

    const studyData = {};
    const specification = await prepareStudy(async (name, path, api, payload, expected) => {
      const result = await call(api, path, payload, expected);
      studyData[name] = result;
      return result;
    }, teacher.api);
    const study = await call(student.api, "/api/v1/study-sessions", {request_id: randomUUID(), specification_id: specification, mode: "exam"}, 201);
    const pdf = await call(teacher.api, "/api/v1/pdf-imports", {request_id: randomUUID(), filename: "practice.pdf",
      data_base64: syntheticPDF(), license: "Синтетический тестовый файл", source_label: "Локальный тест", rights_status: "own"}, 202);
    const fixture = {
      at: at(0), student: student.user.id, assignment: assignment.id, work: work.id, conversation: conversation.id,
      lesson: studyData.seed_lesson.id, collection: studyData.seed_collection.id, pdf: pdf.id, study: study.id,
      states: Object.fromEntries(Object.entries(actors).map(([role, actor]) => [role, actor.storageState])),
    };
    await writeFile(fixturePath, JSON.stringify(fixture), {mode: 0o600, flag: "wx"});
    return fixture;
  } finally {
    await Promise.all(clients.map(api => api.dispose()));
  }
}

await mkdir(join(output, phase), {recursive: true});
await mkdir(screenshots);
const data = process.env.REPET_P2_SEED === "1" ? await seed() : JSON.parse(await readFile(fixturePath, "utf8"));
const calendarDate = new Intl.DateTimeFormat("en-CA", {timeZone: "Europe/Moscow", year: "numeric", month: "2-digit", day: "2-digit"}).format(new Date(data.at));
const publicPaths = {home: "/", login: "/login", register: "/register", forgot: "/forgot-password", reset: "/reset-password",
  verify: "/verify-email", invite: `/invite/${missing}`, tutorInvite: "/tutor-invite", familyInvite: "/family-invite",
  privacy: "/privacy", terms: "/terms"};
const workspacePaths = {
  dashboard: "/dashboard", messages: `/messages?conversation=${data.conversation}`,
  day: `/calendar?view=day&date=${calendarDate}`, week: `/calendar?view=week&date=${calendarDate}`,
  month: `/calendar?view=month&date=${calendarDate}`, planner: "/calendar/planner",
  tasks: "/tasks", assignment: `/tasks/${data.assignment}`, work: `/tasks/${data.work}`, family: "/family",
  child: `/family/${data.student}`, library: "/tasks/library", material: `/tasks/library/${data.lesson}`,
  editor: `/tasks/library/${data.lesson}/edit`, newMaterial: "/tasks/library/new", html: "/tasks/library/html",
  htmlImport: "/tasks/library/html/import", htmlDetail: `/tasks/library/html/${missing}`,
  pdf: "/tasks/library/pdf", pdfDetail: `/tasks/library/pdf/${data.pdf}`, bank: "/tasks/library/bank",
  collections: "/tasks/library/bank/collections", collection: `/tasks/library/bank/collections/${data.collection}`,
  progress: "/tasks/progress", reviews: "/tasks/review", review: `/tasks/review/${missing}`,
  reviewCheck: "/tasks/review/check", study: "/tasks/study", studySession: `/tasks/study/${data.study}`,
  studyReview: "/tasks/study/review", settings: "/settings", workshop: "/teaching/lessons",
  workshopLesson: "/teaching/lessons/unknown-p2-fixture",
};
const keyScreens = {
  public: ["home", "register", "login", "forgot", "reset", "privacy", "terms"],
  teacher: ["dashboard", "messages", "day", "week", "month", "tasks", "work", "planner", "settings", "family", "library", "editor", "bank", "pdfDetail"],
  student: ["dashboard", "messages", "day", "week", "month", "tasks", "assignment", "settings", "material", "studySession", "progress"],
  parent: ["dashboard", "messages", "week", "tasks", "family", "child", "settings"],
};
const quickPages = new Set(["register", "login", "dashboard", "messages", "week", "tasks", "settings", "child", "editor", "studySession"]);
const report = {phase, engine, testTime: data.at, pages: [], checks: [], errors: []};
const browser = await {chromium, firefox, webkit}[engine].launch(engine === "chromium" && process.env.REPET_CHROME_PATH
  ? {executablePath: process.env.REPET_CHROME_PATH} : {});

try {
  for (const role of ["public", "teacher", "student", "parent"]) {
    const context = await browser.newContext({locale: "ru-RU", timezoneId: "Europe/Moscow", reducedMotion: "reduce",
      viewport: {width: 1440, height: 900}, ...(data.states[role] ? {storageState: data.states[role]} : {})});
    const page = await context.newPage();
    await page.clock.setFixedTime(new Date(data.at));
    let screen = "";
    page.on("pageerror", error => report.errors.push({role, screen, name: error.name, message: error.message.slice(0, 250)}));
    for (const [name, path] of Object.entries({...publicPaths, ...workspacePaths})) {
      if (engine !== "chromium" && !quickPages.has(name)) continue;
      screen = name;
      await page.setViewportSize({width: 1440, height: 900});
      try {
        const response = await page.goto(origin + path, {waitUntil: "domcontentloaded", timeout: 25_000});
        if (role !== "public" && Object.hasOwn(workspacePaths, name) && response?.ok()) {
          await page.locator("#content, .full-state h1").first().waitFor({timeout: 9_000});
          const loading = page.locator('#content [aria-busy="true"]').or(page.getByRole("status").filter({hasText: /^Загружаем/}));
          await loading.first().waitFor({state: "hidden", timeout: 9_000});
        }
        if (engine === "webkit") await page.waitForLoadState("networkidle", {timeout: 9_000});
        await page.evaluate(() => document.fonts.ready);
        const summary = await page.evaluate(() => ({
          path: location.pathname,
          headings: [...document.querySelectorAll("main h1, main h2")].slice(0, 5).map(h => h.textContent.trim()),
        }));
        const row = {role, screen: name, response: response?.status(), ...summary, viewportChecks: 0, overflow: [], axe: []};
        report.pages.push(row);
        if (!keyScreens[role].includes(name)) continue;
        if (engine === "chromium" && process.env.REPET_P2_AXE) {
          await page.addScriptTag({path: process.env.REPET_P2_AXE});
          row.axe = await page.evaluate(async () => {
            const result = await window.axe.run({runOnly: {type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"]}});
            return result.violations.map(({id, impact, nodes}) => ({id, impact, targets: nodes.map(node => node.target)}));
          });
        }
        for (const [width, height] of (engine === "chromium" ? widths : [[390, 844], [1440, 900]])) {
          await page.setViewportSize({width, height});
          await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
          const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
          row.viewportChecks++;
          if (scrollWidth > width + 1) row.overflow.push({width, height, scrollWidth});
          if (width === 390 || width === 1440) {
            await page.screenshot({path: join(screenshots, `${role}-${name}-${width}.png`), animations: "disabled", caret: "hide"});
          }
        }
      } catch (error) {
        report.errors.push({role, screen, name: error.name, message: error.message.slice(0, 250)});
      }
    }
    await context.close();
  }

  for (const viewport of (engine === "firefox" ? [] : [{width: 390, height: 844}, {width: 820, height: 1180}])) {
    const context = await browser.newContext({viewport, hasTouch: true, isMobile: true,
      locale: "ru-RU", timezoneId: "Europe/Moscow", reducedMotion: "reduce", storageState: data.states.student});
    const page = await context.newPage();
    await page.goto(origin + "/dashboard");
    const menu = page.getByRole("button", {name: "Открыть меню"});
    await menu.tap();
    const drawer = page.getByRole("dialog", {name: "Мобильное меню"});
    await drawer.waitFor();
    await page.keyboard.press("Escape");
    const closedOnEscape = !await drawer.isVisible();
    const focusRestored = await menu.evaluate(el => el === document.activeElement);
    if (closedOnEscape) await menu.tap();
    await drawer.getByRole("link", {name: "Сообщения"}).tap();
    await page.waitForURL("**/messages");
    report.checks.push({scenario: "touch drawer, Escape, route navigation", viewport, closedOnEscape, focusRestored, messagesOpened: true});
    await context.close();
  }
} finally {
  await browser.close();
  await writeFile(join(screenshots, "report.json"), JSON.stringify(report, null, 2) + "\n");
}
const summary = {
  phase, engine, pages: report.pages.length,
  checks: report.pages.reduce((sum, page) => sum + page.viewportChecks, 0),
  overflow: report.pages.reduce((sum, page) => sum + page.overflow.length, 0),
  axe: report.pages.reduce((sum, page) => sum + page.axe.length, 0),
  errors: report.errors.length,
  interactions: report.checks,
};
console.log(JSON.stringify(summary));
if (phase === "after" && (summary.overflow || summary.axe || summary.errors ||
    report.checks.some(check => !check.closedOnEscape || !check.focusRestored || !check.messagesOpened))) {
  process.exitCode = 1;
}
