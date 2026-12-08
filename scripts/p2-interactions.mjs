import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFile } from "node:fs/promises";

const {chromium, firefox, webkit, expect: baseExpect} = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
const expect = baseExpect.configure({timeout: 15_000});
const url = new URL(process.env.REPET_P2_URL || process.env.REPET_E2E_URL);
assert.equal(url.protocol, "http:");
assert.equal(url.hostname, "127.0.0.1");
const fixture = JSON.parse(await readFile("tmp/p2/fixture.json", "utf8"));
const engine = process.env.REPET_P2_ENGINE || "chromium";
const browser = await {chromium, firefox, webkit}[engine].launch(engine === "chromium" && process.env.REPET_CHROME_PATH ?
  {executablePath: process.env.REPET_CHROME_PATH} : {});
const open = async (role, mobile = false) => {
  const context = await browser.newContext({storageState: fixture.states[role], locale: "ru-RU", timezoneId: "Europe/Moscow",
    reducedMotion: "reduce", viewport: mobile ? {width: 390, height: 844} : {width: 1440, height: 900},
    ...(mobile && engine !== "firefox" ? {isMobile: true, hasTouch: true} : {})});
  const page = await context.newPage();
  await page.clock.setFixedTime(new Date(fixture.at));
  return page;
};

async function verify(name, role, mobile, run) {
  const page = await open(role, mobile);
  try {
    await run(page);
    console.log(`PASS ${engine} ${name}`);
  } catch (error) {
    process.exitCode = 1;
    console.error(`FAIL ${engine} ${name}: ${error.message}`);
  } finally {
    await page.context().close();
  }
}

try {
  await verify("семейная ссылка сохраняется до входа", "public", false, async page => {
    const destination = `/family/${fixture.student}?view=billing`;
    await page.goto(url.origin + destination);
    const login = new URL(page.url());
    assert.equal(login.pathname, "/login");
    assert.equal(login.searchParams.get("returnTo"), destination);
  });

  await verify("навигация, Escape, возврат фокуса", "student", true, async page => {
    await page.goto(url.origin + "/dashboard");
    const toggle = page.getByRole("button", {name: "Открыть меню"});
    await toggle.focus();
    await page.keyboard.press("Enter");
    const drawer = page.getByRole("dialog", {name: "Мобильное меню"});
    await expect(drawer.getByRole("link", {name: "Главное"})).toHaveAttribute("aria-current", "page");
    await expect(drawer.getByRole("button", {name: "Закрыть меню"})).toBeFocused();
    await page.keyboard.press("Shift+Tab");
    await expect(page.getByRole("link", {name: "Перейти к содержимому"})).not.toBeFocused();
    await page.keyboard.press("Escape");
    await expect(drawer).toBeHidden();
    await expect(toggle).toBeFocused();
    if (engine !== "firefox") {
      await toggle.tap();
      await expect(drawer).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(toggle).toBeFocused();
    }
    const bell = page.getByRole("button", {name: "Открыть уведомления"});
    await bell.click();
    await expect(page.getByRole("region", {name: "Уведомления"})).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("region", {name: "Уведомления"})).toBeHidden();
    await expect(bell).toBeFocused();
  });

  await verify("диалоги, мобильная форма и черновик", "student", true, async page => {
    await page.goto(url.origin + "/messages");
    const thread = page.getByRole("region", {name: "Активный чат"});
    await expect(thread).toBeHidden();
    const row = page.locator(".dialog-row").first();
    const openThread = () => engine === "firefox" ? row.click() : row.tap();
    await openThread();
    await expect(thread).toBeVisible();
    const composer = page.getByRole("textbox", {name: "Сообщение", exact: true});
    await expect(composer).toBeInViewport();
    await composer.fill("Черновик интерфейсной проверки");
    await page.getByRole("button", {name: "К диалогам"}).click();
    await expect(thread).toBeHidden();
    await openThread();
    await expect(composer).toHaveValue("Черновик интерфейсной проверки");
    await page.goBack();
    await expect(thread).toBeHidden();
  });

  await verify("конец месяца и прямое открытие занятия", "teacher", false, async page => {
    await page.goto(url.origin + "/calendar?view=month&date=2026-01-31");
    await page.getByRole("button", {name: "Следующий период"}).click();
    await expect(page).toHaveURL(/date=2026-02-28/);
    await page.goto(url.origin + "/dashboard");
    await page.getByRole("link", {name: "Повторение дробей и смешанных чисел"}).click();
    await expect(page.getByRole("region", {name: "Выбранное занятие"})).toContainText("Повторение дробей и смешанных чисел");
    await page.goto(url.origin + "/dashboard");
    await page.getByRole("link", {name: "Добавить занятие"}).click();
    await expect(page).toHaveURL(/action=create/);
    await expect(page.getByLabel("Тема", {exact: true})).toBeVisible();
  });

  await verify("фильтр задания сохраняется после обновления", "student", false, async page => {
    await page.goto(url.origin + "/tasks");
    const filter = page.getByRole("button", {name: "На проверке", exact: true});
    await filter.click();
    await expect(page).toHaveURL(/status=submitted/);
    await page.reload();
    await expect(filter).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByRole("button", {name: /Решение на проверку/})).toBeVisible();
  });

  await verify("клавиатурный предпросмотр урока", "teacher", false, async page => {
    await page.goto(url.origin + `/tasks/library/${fixture.lesson}/edit`);
    const edit = page.getByRole("tab", {name: "Редактирование"});
    const preview = page.getByRole("tab", {name: "Предпросмотр"});
    await edit.focus();
    await page.keyboard.press("ArrowRight");
    await expect(preview).toBeFocused();
    await expect(preview).toHaveAttribute("aria-selected", "true");
    await page.keyboard.press("Home");
    await expect(edit).toBeFocused();
    await expect(edit).toHaveAttribute("aria-selected", "true");
  });

  await verify("техническая ошибка скрыта и доступен повтор", "student", false, async page => {
    await page.route("**/api/v1/dashboard", route => route.fulfill({status: 502, contentType: "application/json",
      body: '{"error":{"code":"gateway_error","message":"P2_INTERNAL_DIAGNOSTIC_SENTINEL"}}'}), {times: 1});
    await page.goto(url.origin + "/dashboard");
    await expect(page.locator("main").getByRole("alert")).toContainText("Сервис временно недоступен");
    await expect(page.locator("body")).not.toContainText("P2_INTERNAL_DIAGNOSTIC_SENTINEL");
    await page.getByRole("button", {name: "Повторить"}).click();
    await expect(page.getByRole("heading", {name: /Михаил Александрович/})).toBeVisible();
  });
} finally {
  await browser.close();
}
