import assert from "node:assert/strict";
import { createRequire } from "node:module";
import test from "node:test";

const baseURL = process.env.REPET_E2E_URL;

async function openPricingForm(page, expect) {
  await page.goto(baseURL + "/#pricing");
  const opener = page.locator("#pricing").getByRole("button", { name: "Записаться бесплатно" });
  // The fragment scroll and font loading can still move a short viewport.
  // Wait for a stable, fully visible target. Never repeat the tap itself.
  await page.evaluate(async () => { await document.fonts.ready; });
  await expect.poll(() => opener.evaluate(async el => {
    el.scrollIntoView({ block: "center", behavior: "instant" });
    const y = el.getBoundingClientRect().top;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    const rect = el.getBoundingClientRect();
    return Math.abs(y - rect.top) < 1 && rect.top >= 0 && rect.bottom <= innerHeight;
  })).toBe(true);
  await opener.tap();
  return opener;
}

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

  const opener = await openPricingForm(page, expect);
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

async function applicationFixture(t) {
  const { chromium, expect } = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
  const browser = await chromium.launch({ headless: true, executablePath: process.env.REPET_CHROME_PATH });
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 320, height: 240 }, hasTouch: true, isMobile: true });
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  t.after(() => assert.deepEqual(errors, []));
  const panel = page.getByRole("dialog", { name: "Бесплатный пробный урок" });
  const open = async () => {
    await openPricingForm(page, expect);
    await expect(panel).toBeVisible();
  };
  return { page, panel, expect, open };
}

test("application recovers from missing and malformed notices without sending or losing contact", {
  skip: !baseURL && "Set REPET_E2E_URL", timeout: 45_000,
}, async t => {
  const { page, panel, expect, open } = await applicationFixture(t);
  let reads = 0;
  let submissions = 0;
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  await page.route("**/api/v1/tutor-applications", async route => {
    submissions++;
    await route.abort();
  });
  await page.route("**/api/v1/tutor-applications/notice", async route => {
    reads++;
    if (reads === 1) {
      await pending;
      return route.fulfill({ status: 503, json: {} });
    }
    const notice = { version: "fixture-v1", mode: "inbox", href: "/privacy#tutor-application" };
    if (reads === 2) notice.version = "";
    if (reads === 3) notice.mode = "unknown";
    if (reads === 4) notice.href = "/unrelated";
    await route.fulfill({ json: notice });
  });
  await open();
  const contact = panel.getByLabel("Телефон, email или @ник в Telegram");
  await contact.fill("retry@example.test");
  await expect(panel.getByRole("button", { name: "Загружаем условия…" })).toBeDisabled();
  await contact.press("Enter");
  await expect(panel.getByRole("checkbox")).toHaveCount(0);
  assert.equal(submissions, 0);
  release();
  const retry = panel.getByRole("button", { name: "Повторить загрузку условий" });
  for (let attempt = 1; attempt <= 4; attempt++) {
    await expect(retry).toBeEnabled();
    await expect(panel.getByRole("alert")).toContainText("Не удалось открыть");
    await expect(panel.getByRole("checkbox")).toHaveCount(0);
    await expect(contact).toHaveValue("retry@example.test");
    assert.equal(reads, attempt);
    await retry.tap();
  }
  await expect(panel.getByRole("checkbox")).not.toBeChecked();
  await expect(panel.getByRole("checkbox")).toBeVisible();
  await expect(contact).toHaveValue("retry@example.test");
  assert.equal(reads, 5);
  assert.equal(submissions, 0);
});

test("inbox to SMTP change asks again and omits the former optional fields on a short screen", {
  skip: !baseURL && "Set REPET_E2E_URL", timeout: 45_000,
}, async t => {
  const { page, panel, expect, open } = await applicationFixture(t);
  const sent = [];
  let mode = "inbox";
  await page.route("**/api/v1/tutor-applications/notice", route => route.fulfill({
    json: { version: "sample." + mode, mode, href: "/privacy#tutor-application" }
  }));
  await page.route("**/api/v1/tutor-applications", async route => {
    sent.push({ body: route.request().postDataJSON(), key: route.request().headers()["idempotency-key"] });
    if (sent.length === 1) {
      mode = "smtp";
      return route.fulfill({ status: 409, json: { error: { code: "application_notice_changed" } } });
    }
    return route.fulfill({ status: 201, json: { status: "sent" } });
  });
  await open();
  await panel.getByLabel("Как к вам обращаться").fill("Тест");
  const contact = panel.getByLabel("Телефон, email или @ник в Telegram");
  await contact.fill("mode@example.test");
  await panel.getByRole("radio").first().check();
  await panel.getByPlaceholder("Например, 8 класс").fill("9 класс");
  const note = panel.getByLabel("Комментарий");
  await note.fill("Только для личного кабинета");
  await expect(note).toBeInViewport();
  const consent = panel.getByRole("checkbox");
  await consent.check();
  const submit = panel.getByRole("button", { name: "Записаться на бесплатный пробный урок" });
  await submit.tap();
  await expect(panel.getByText(/Согласен на отправку имени/)).toBeVisible();
  await expect(consent).not.toBeChecked();
  await expect(contact).toHaveValue("mode@example.test");
  await expect(note).toHaveCount(0);
  await submit.tap();
  await expect(consent).toBeFocused();
  assert.equal(sent.length, 1);
  assert.equal(await panel.evaluate(el => el.scrollWidth <= el.clientWidth), true);
  await consent.check();
  await submit.tap();
  await expect(page.getByRole("heading", { name: "Заявка принята" })).toBeVisible();
  assert.equal(sent.length, 2);
  assert.equal(sent[0].body.note, "Только для личного кабинета");
  assert.equal(sent[1].body.note, "");
  assert.equal(sent[1].body.grade, "");
  assert.equal(sent[1].body.consent_version, "sample.smtp");
  assert.ok(sent[0].key && sent[1].key && sent[0].key !== sent[1].key);
});

test("unavailable application mode prevents submission", {
  skip: !baseURL && "Set REPET_E2E_URL", timeout: 30_000,
}, async t => {
  const { page, panel, expect, open } = await applicationFixture(t);
  let count = 0;
  await page.route("**/api/v1/tutor-applications", async route => { count++; await route.abort(); });
  await page.route("**/api/v1/tutor-applications/notice", route => route.fulfill({
    json: { version: "paused", mode: "unavailable", href: "/privacy#tutor-application" }
  }));
  await open();
  await expect(panel.getByRole("button", { name: "Приём заявок приостановлен" })).toBeDisabled();
  await expect(panel.getByRole("checkbox")).toHaveCount(0);
  await panel.getByLabel("Как к вам обращаться").press("Enter");
  assert.equal(count, 0);
});
