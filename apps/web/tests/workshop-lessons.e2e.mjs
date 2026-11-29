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

  await page.goto(`${baseURL}/teaching/lessons`);
  await expect(page.getByRole("heading", { name: "Мастерская уроков", exact: true })).toBeVisible();
  await expect(page.getByText("В мастерской пока нет уроков.", { exact: true })).toBeVisible();
  await expect(page.locator(".lesson-tile")).toHaveCount(0);

  await page.goto(`${baseURL}/teaching/lessons/parity`);
  await expect(page.locator("iframe.lesson-frame")).toHaveCount(0);
  for (const path of ["/lesson-content/parity", "/lesson-content/parity/source"]) {
    assert.equal((await anonymous.get(path)).status(), 401);
    assert.equal((await student.get(path)).status(), 403);
    assert.equal((await teacher.get(path)).status(), 404);
  }
});
