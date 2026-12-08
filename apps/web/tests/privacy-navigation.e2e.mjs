import test from "node:test";
import { createRequire } from "node:module";

const { chromium, expect: baseExpect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
const expect = baseExpect.configure({ timeout: 15000 });
const baseURL = process.env.REPET_E2E_URL || "http://127.0.0.1:3007";

async function openBrowser(t) {
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());
  return browser;
}

async function returnFromPrivacy(page, policyLink, path, mobile, afterBack) {
  await policyLink.scrollIntoViewIfNeeded();
  await expect(policyLink).toBeInViewport();
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
  const scrollY = await page.evaluate(() => window.scrollY);

  if (mobile) await policyLink.tap();
  else await policyLink.click();
  await expect(page).toHaveURL(baseURL + "/privacy");
  await expect(page.getByRole("heading", { name: "Политика конфиденциальности" })).toBeVisible();

  await page.goBack();
  await expect(page).toHaveURL(baseURL + path);
  await afterBack?.();
  await expect(policyLink).toBeInViewport();
  await expect.poll(() => page.evaluate((position) => Math.abs(window.scrollY - position), scrollY)).toBeLessThanOrEqual(4);
}

test("browser Back restores the landing page and its scroll after opening privacy from a pricing URL", { timeout: 120000 }, async t => {
  const browser = await openBrowser(t);
  for (const width of [1440, 375]) {
    const mobile = width === 375;
    const context = await browser.newContext({ viewport: { width, height: 900 }, hasTouch: mobile, isMobile: mobile });
    const page = await context.newPage();
    await page.goto(baseURL, { waitUntil: "domcontentloaded" });
    const pricingLink = page.getByRole("link", { name: "Стоимость занятий" });
    if (mobile) await pricingLink.tap();
    else await pricingLink.click();
    await expect(page).toHaveURL(baseURL + "/#pricing");
    await expect(page.getByRole("heading", { name: "Сколько стоят занятия" })).toBeInViewport();

    await returnFromPrivacy(page, page.getByRole("link", { name: "Конфиденциальность", exact: true }), "/#pricing", mobile);
    await context.close();
  }
});

test("browser Back restores the privacy section and its scroll when sessions load late", { timeout: 120000 }, async t => {
  const browser = await openBrowser(t);
  const context = await browser.newContext({ baseURL, viewport: { width: 375, height: 900 }, hasTouch: true, isMobile: true });
  await context.addCookies([{ name: "repet_session", value: "privacy-navigation-fixture", url: baseURL }]);
  await context.route("**/api/v1/dashboard*", route => route.fulfill({ json: {
    user: { role: "student", display_name: "Тестовый ученик", email: "privacy@example.test", timezone: "Europe/Moscow" },
    relations: [], lessons: [], assignments: [], conversations: [], notifications: [],
  } }));
  const sessions = Array.from({ length: 4 }, (_, index) => ({
    id: `session-${index}`, current: index === 0,
    created_at: "2026-12-01T08:00:00Z", expires_at: "2026-12-10T08:00:00Z",
  }));
  const { promise: waitForSessions, resolve: releaseSessions } = Promise.withResolvers();
  let waitOnReturn = false;
  await context.route("**/api/v1/auth/sessions?**", async route => {
    if (waitOnReturn) await waitForSessions;
    return route.fulfill({ json: { items: sessions, total: sessions.length, offset: 0, limit: 100 } });
  });
  await context.route("**/api/v1/account/deletion-request", route => route.fulfill({ json: { requested_at: null } }));
  await context.route("**/api/v1/notifications*", route => route.fulfill({ json: { notifications: [] } }));
  const page = await context.newPage();
  await page.goto("/settings");
  await page.getByRole("link", { name: "Приватность", exact: true }).tap();
  await expect(page).toHaveURL(baseURL + "/settings#privacy");
  const section = page.locator("#privacy");
  await expect(page.getByRole("button", { name: "Запросить удаление аккаунта" })).toBeEnabled();
  await expect(page.getByText("Загружаем сеансы…")).toBeHidden();

  waitOnReturn = true;
  await returnFromPrivacy(page, section.getByRole("link", { name: "Политика конфиденциальности" }), "/settings#privacy", true, async () => {
    try {
      await expect(page.getByText("Загружаем сеансы…")).toBeVisible();
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)));
    } finally {
      releaseSessions();
    }
    await expect(page.getByText("Загружаем сеансы…")).toBeHidden();
  });
  await expect(section.getByRole("link", { name: "Скачать свои данные" })).toBeVisible();
});
