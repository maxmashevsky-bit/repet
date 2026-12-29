import assert from "node:assert/strict";
import { createRequire } from "node:module";
import test from "node:test";

const baseURL = process.env.REPET_E2E_URL;

test("mobile application preserves inputs, refreshes consent and reuses an accepted request key", {
  skip: !baseURL && "Set REPET_E2E_URL for the isolated web stand",
  timeout: 60_000,
}, async t => {
  const { chromium, expect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 375, height: 430 }, isMobile: true, hasTouch: true });
  const submissions = [];
  let version = "fixture-v1";
  await page.route("**/api/v1/tutor-applications/notice", route => route.fulfill({
    json: { version, href: "/privacy#tutor-application", mode: "inbox" },
  }));
  await page.route("**/api/v1/tutor-applications", async route => {
    const request = route.request();
    submissions.push({ body: request.postDataJSON(), key: request.headers()["idempotency-key"] });
    switch (submissions.length) {
      case 1:
        version = "fixture-v2";
        await route.fulfill({ status: 409, json: { error: { code: "application_notice_changed" } } });
        break;
      case 2:
        await route.abort("connectionreset");
        break;
      default:
        await route.fulfill({ status: 201, json: { status: "sent" } });
    }
  });

  await page.goto(baseURL + "/#pricing");
  const opener = page.locator("#pricing").getByRole("button", { name: "Записаться бесплатно" });
  await opener.tap();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(dialog.getByRole("button", { name: "Закрыть анкету" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(opener).toBeFocused();
  await opener.press("Enter");
  const panel = page.getByRole("dialog", { name: "Бесплатный пробный урок" });
  const name = panel.getByLabel("Как к вам обращаться");
  const contact = panel.getByLabel("Телефон, email или @ник в Telegram");
  const consent = panel.getByRole("checkbox");
  const submit = panel.getByRole("button", { name: "Записаться на бесплатный пробный урок" });
  await expect(consent).toBeVisible();
  await submit.tap();
  await expect(name).toBeFocused();
  await expect(panel.getByRole("alert")).toContainText("Укажите");
  assert.equal(submissions.length, 0);
  await name.fill("Александра Константинопольская-Рождественская");
  await contact.fill("application@example.test");
  await panel.getByRole("radio").first().check();
  await panel.getByLabel("Комментарий").fill("Длинный комментарий для проверки прокрутки внутри формы.");
  await consent.check();

  const policyLink = panel.getByRole("link", { name: "Условия обработки заявки" });
  await policyLink.scrollIntoViewIfNeeded();
  const [policyTab] = await Promise.all([page.waitForEvent("popup"), policyLink.tap()]);
  await expect(policyTab).toHaveURL(new URL("/privacy#tutor-application", baseURL).href);
  await policyTab.close();
  await expect(policyLink).toBeInViewport();
  await expect(consent).toBeChecked();
  await expect(contact).toHaveValue("application@example.test");

  for (const width of [320, 375, 768, 1440]) {
    await page.setViewportSize({ width, height: 430 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await expect(submit).toBeInViewport();
  }
  await page.setViewportSize({ width: 375, height: 430 });
  await submit.press("Enter");
  await expect(panel.getByRole("alert")).toContainText("Условия обновились");
  await expect(consent).not.toBeChecked();
  await expect(contact).toHaveValue("application@example.test");
  await consent.check();
  await submit.tap();
  await expect(panel.getByRole("alert")).toContainText("Пока не удалось");
  await submit.tap();
  await expect(page.getByRole("heading", { name: "Заявка принята" })).toBeVisible();
  assert.equal(submissions.length, 3);
  assert.equal(submissions[0].body.consent_version, "fixture-v1");
  assert.equal(submissions[1].body.consent_version, "fixture-v2");
  assert.notEqual(submissions[1].key, submissions[0].key);
  assert.deepEqual(submissions[2], submissions[1]);
  await page.keyboard.press("Escape");
  await expect(opener).toBeFocused();
});
