import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { registerFixture } from "./auth-fixtures.mjs";

const require = createRequire(import.meta.url);
const { chromium, request, expect } = require(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
const baseURL = process.env.REPET_E2E_URL || "http://127.0.0.1:3004";

test("teacher dashboard has no workshop shortcut and the bundled lessons are unavailable", { timeout: 120000 }, async (t) => {
  const browser = await chromium.launch({
    headless: true,
    ...(process.env.REPET_CHROME_PATH ? { executablePath: process.env.REPET_CHROME_PATH } : {}),
  });
  const teacher = await request.newContext({ baseURL });
  const student = await request.newContext({ baseURL });
  const anonymous = await request.newContext({ baseURL });
  t.after(() => Promise.all([browser.close(), teacher.dispose(), student.dispose(), anonymous.dispose()]));

  const suffix = crypto.randomUUID();
  for (const [api, role] of [[teacher, "tutor"], [student, "student"]]) {
    await registerFixture(api, baseURL, {
      email: `${role}-workshop-${suffix}@example.test`,
      display_name: "Проверка мастерской",
      password: "WorkshopTest123!",
      role,
      accept_terms: true,
    });
  }

  const context = await browser.newContext({ storageState: await teacher.storageState() });
  const page = await context.newPage();
  await page.goto(`${baseURL}/dashboard`);
  await expect(page.getByRole("navigation", { name: "Инструменты преподавателя" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Мастерская уроков", exact: true })).toHaveCount(0);

  const bundledLessons = ["parity", "many-and-few"];
  const workshopPages = ["/teaching/lessons", ...bundledLessons.map(slug => `/teaching/lessons/${slug}`)];
  for (const path of workshopPages) {
    const response = await anonymous.get(path, { maxRedirects: 0 });
    assert.equal(response.status(), 307, `guest ${path}`);
    const destination = new URL(response.headers().location, baseURL);
    assert.equal(destination.pathname, "/login");
    assert.equal(destination.searchParams.get("returnTo"), path);
    assert.equal((await student.get(path, { maxRedirects: 0 })).status(), 404, `student ${path}`);
    assert.equal((await teacher.get(path, { maxRedirects: 0 })).status(), 404, `teacher ${path}`);
  }

  const lessonContent = bundledLessons.flatMap(slug => [`/lesson-content/${slug}`, `/lesson-content/${slug}/source`]);
  for (const [role, api] of [["guest", anonymous], ["student", student], ["teacher", teacher]]) {
    for (const path of lessonContent) {
      assert.equal((await api.get(path, { maxRedirects: 0 })).status(), 404, `${role} ${path}`);
    }
  }
});
