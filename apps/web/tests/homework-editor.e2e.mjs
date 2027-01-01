import test from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { randomUUID } from "node:crypto";
import { join } from "node:path";
import { mkdir, readFile } from "node:fs/promises";
import { registerFixture } from "./auth-fixtures.mjs";

const baseURL = process.env.REPET_E2E_URL;

test(
  "homework editor presets, group issue and a written report without scores",
  {
    skip: (!baseURL || !process.env.REPET_TEST_PDF) && "Use scripts/ci-browser.sh with the PDF fixture",
    timeout: 180000,
  },
  async (t) => {
    assert.equal(new URL(baseURL).hostname, "127.0.0.1");
    const pw = createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE || "playwright/test");
    const expect = pw.expect.configure({ timeout: 20000 });
    const browser = await pw.chromium.launch({
      headless: true,
      executablePath: process.env.REPET_CHROME_PATH,
    });
    t.after(() => browser.close());

    async function account(role, name) {
      const page = await browser.newPage({
        baseURL,
        viewport: { width: role === "tutor" ? 1280 : 375, height: 900 },
      });
      page.on("dialog", (dialog) => dialog.accept());
      const email = "editor-" + randomUUID() + "@example.test";
      await registerFixture(page.request, baseURL, {
        role,
        email,
        display_name: name,
        password: "Test!" + randomUUID(),
        accept_terms: true,
      });
      if (role === "student") {
        const invite = await tp.request.post("/api/v1/invitations", { data: { student_email: email } });
        assert.equal(invite.status(), 201);
        const { token } = await invite.json();
        const accepted = await page.request.post("/api/v1/invitations/" + token + "/accept", { data: {} });
        assert.equal(accepted.status(), 201);
      }
      return page;
    }
    async function shot(page, name) {
      const dir = process.env.REPET_QA_SCREENSHOTS;
      if (!dir) return;
      await mkdir(dir, { recursive: true });
      await page.screenshot({ path: join(dir, name + ".png"), fullPage: true, animations: "disabled" });
    }
    const button = (page, name) => page.getByRole("button", { name, exact: true });
    const tp = await account("tutor", "Проверка редактора");
    const sp = await account("student", "Александра Первая");
    await account("student", "Андрей Второй");
    await tp.goto("/tasks/homework");
    const input = tp.getByLabel("Тестовые задания", { exact: true }),
      manual = tp.getByLabel("Развёрнутые ответы", { exact: true });
    const check = async (a, b) => {
      await expect(input).toHaveValue(String(a));
      await expect(manual).toHaveValue(String(b));
      await expect(tp.getByRole("button", { name: /Редактировать №/ })).toHaveCount(a + b);
    };
    const set = async (a, b) => {
      for (const [el, n] of [
        [input, a],
        [manual, b],
      ]) {
        await el.fill(String(n));
        await el.blur();
      }
      await check(a, b);
    };
    for (const [label, a, b] of [
      ["ЕГЭ · Профиль", 12, 7],
      ["ОГЭ", 19, 6],
      ["ЕГЭ · База", 21, 0],
      ["Только тест", 10, 0],
      ["Только письменные решения", 0, 5],
      ["Смешанная работа", 10, 5],
    ]) {
      await tp.getByLabel("Шаблон работы").selectOption({ label });
      await check(a, b);
    }
    for (const [a, b] of [
      [10, 5],
      [15, 0],
      [0, 5],
      [1, 1],
      [20, 10],
      [1, 0],
      [0, 1],
      [2, 1],
    ])
      await set(a, b);
    await tp.getByLabel("Нумерация с").fill("13");
    await button(tp, "Редактировать №13").click();
    await tp.getByLabel("Тип ответа").selectOption("text");
    await tp.getByLabel("Правильный ответ", { exact: true }).fill("012|ABC");
    await tp.getByLabel("Условие номера").fill("Код");
    await button(tp, "Ниже").click();
    await expect(tp.getByRole("heading", { name: "№14" })).toBeVisible();
    await expect(tp.getByLabel("Правильный ответ", { exact: true })).toHaveValue("012|ABC");
    await button(tp, "Дублировать").click();
    await expect(tp.getByRole("heading", { name: "№15" })).toBeVisible();
    await button(tp, "Удалить").click();
    await button(tp, "Вставить ответы").click();
    for (const data of ["1\n\n3", "1\n2\n3", "1"]) {
      await tp.getByLabel("Правильные ответы по одному в строке").fill(data);
      await button(tp, "Применить ключи").click();
      await expect(tp.getByText(/Вставьте ровно 2/)).toBeVisible();
    }
    await tp.getByLabel("Правильные ответы по одному в строке").fill("0,5\n012|ABC");
    await button(tp, "Применить ключи").click();
    await expect(tp.getByText("Ключи · 2 из 2")).toBeVisible();
    await button(tp, "Параметры").click();
    const name = "Геометрия · письменная работа";
    await tp.getByLabel("Название работы").fill(name);
    const png = {
      name: "sheet.png",
      mimeType: "image/png",
      buffer: await tp.getByText("Ключи · 2 из 2").screenshot(),
    };
    const sheet = tp.getByLabel(/Лист заданий/);
    await sheet.setInputFiles(png);
    const saved = () =>
      expect(tp.getByRole("status").filter({ hasText: /Сохранено · Версия/ })).toBeVisible();
    await saved();
    await sheet.setInputFiles(process.env.REPET_TEST_PDF);
    await saved();
    await set(0, 5);
    await saved();
    const deadline = new Date(Date.now() + 36 * 3600000).toISOString().slice(0, 16);
    await tp.getByLabel("Срок сдачи").fill(deadline);
    await tp.getByLabel("Выдать нескольким ученикам").check();
    const group = tp.getByRole("group", { name: "Ученики", exact: true });
    await group.getByLabel(/Александра/).check();
    await group.getByLabel(/Андрей Второй/).check();
    await button(tp, "Сохранить в библиотеку").click();
    await saved();
    await button(tp, "Предпросмотр").first().click();
    await expect(tp.getByRole("heading", { name })).toBeVisible();
    await button(tp, "Параметры").click();
    await shot(tp, "09-group");
    await button(tp, "Выдать задание").click();
    await expect(tp.getByText("Задание выдано · 2")).toBeVisible();
    // Changing a library copy must not retain the previous recipients.
    await button(tp, "Библиотека").first().click();
    await button(tp, "Скопировать").first().click();
    await expect(tp.getByRole("combobox", { name: "Ученик", exact: true })).toHaveValue("");
    await expect(tp.getByLabel("Срок сдачи")).toHaveValue("");
    await tp.getByLabel("Название работы").fill("Новая редакция");
    await saved();
    await sp.goto("/tasks");
    await sp.getByText(name, { exact: true }).first().click();
    await sp.getByRole("link", { name: /Решать задание/ }).click();
    const upload = sp.getByLabel("Прикрепить фото или PDF");
    await upload.setInputFiles([png, { ...png, name: "photo2.png" }]);
    await expect(sp.getByText("Черновик сохранён")).toBeVisible();
    await button(sp, "Удалить").first().click();
    await expect(sp.getByText("Черновик сохранён")).toBeVisible();
    await upload.setInputFiles(process.env.REPET_TEST_PDF);
    await expect(sp.getByText("Черновик сохранён")).toBeVisible();
    await sp.reload();
    await expect(sp.getByRole("link", { name: "photo2.png" })).toBeVisible();
    await expect(sp.getByRole("link", { name: "own-exercises.pdf" })).toBeVisible();
    await expect(sp.getByRole("link", { name: "sheet.png" })).toHaveCount(0);
    await button(sp, "Отправить преподавателю").click();
    await expect(sp.getByText(/Решения отправлены/)).toBeVisible();
    await expect(sp.locator("main")).not.toContainText(/%|Тестовая часть|\d+\s*\/\s*\d+/);
    await shot(sp, "10-written");
    const url = sp.url();
    await tp.goto("/messages");
    const submission = tp.locator('a[href*="' + new URL(url).pathname + '?attempt=1"]');
    if (!(await submission.count())) {
      await tp.locator(".dialog-row").filter({ hasText: "Александра Первая" }).first().click();
    }
    await submission.click();
    const solution = tp.getByRole("link", { name: "own-exercises.pdf", exact: true });
    const [pdf] = await Promise.all([tp.waitForEvent("download"), solution.click()]);
    assert.deepEqual(await readFile(await pdf.path()), await readFile(process.env.REPET_TEST_PDF));
    await tp.getByLabel("Мой отчёт").fill("Решения приняты без баллов.");
    await button(tp, "Отправить отчёт").click();
    await expect(tp.getByText("Решения приняты без баллов.")).toBeVisible();
    await sp.reload();
    await expect(sp.getByText("Решения приняты без баллов.")).toBeVisible();
    await shot(sp, "11-report");
  },
);
