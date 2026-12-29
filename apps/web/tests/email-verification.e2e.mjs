import test from "node:test";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {mkdir} from "node:fs/promises";
import {fileURLToPath} from "node:url";
import { confirmationLink, issueTutorInvitation } from "./auth-fixtures.mjs";
const{chromium,request,expect:baseExpect}=createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE||"playwright/test"),expect=baseExpect.configure({timeout:15000});
const baseURL=process.env.REPET_MAIL_E2E_URL,mailURL=process.env.REPET_MAILPIT_URL,dir=fileURLToPath(new URL("../../../tmp/release/",import.meta.url));

async function submitRegistration(page, email) {
  await page.getByLabel("Имя и фамилия", { exact: true }).fill("Проверка подтверждения почты");
  await page.getByLabel("Электронная почта", { exact: true }).fill(email);
  await page.getByLabel("Пароль", { exact: true }).fill("MailBrowser123!");
  await page.getByRole("checkbox").check();
  await page.getByRole("button", { name: "Создать аккаунт", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Подтвердите почту", exact: true })).toBeVisible();
}

async function confirmInBrowser(page, email) {
  await page.goto(await confirmationLink(baseURL, email));
  const confirm = page.getByRole("button", { name: "Подтвердить электронную почту", exact: true });
  await expect(confirm).toBeVisible();
  assert.equal(new URL(page.url()).hash, "");
  await confirm.click();
  await expect(page.getByRole("heading", { name: "Почта подтверждена", exact: true })).toBeVisible();
}

async function acceptInvitationAfterVerification(browser, teacher) {
  const email = `invite-verify-${crypto.randomUUID()}@example.test`;
  const invitation = await teacher.post(baseURL + "/api/v1/invitations", { data: { student_email: email } });
  assert.equal(invitation.status(), 201);
  const { accept_url } = await invitation.json();
  const tutor = await (await teacher.get(baseURL + "/api/v1/me")).json();
  const context = await browser.newContext();
  try {
    const page = await context.newPage();
    const taskPath = "/tasks?task=sample&view=assigned";
    await page.goto(baseURL + taskPath);
    assert.equal(new URL(page.url()).searchParams.get("returnTo"), taskPath);
    await page.goto(baseURL + accept_url);
    await page.getByRole("link", { name: "Войти", exact: true }).click();
    await page.getByRole("link", { name: "Нет аккаунта? Создать", exact: true }).click();
    await submitRegistration(page, email);
    assert.equal((await context.request.get(baseURL + "/api/v1/relations")).status(), 403);
    const workspaceTab = await context.newPage();
    await workspaceTab.goto(baseURL + taskPath);
    await expect(workspaceTab).toHaveURL(baseURL + "/verify-email");
    const mailTab = await context.newPage();
    await confirmInBrowser(mailTab, email);
    await mailTab.getByRole("button", { name: "Вернуться к приглашению", exact: true }).click();
    await expect(mailTab).toHaveURL(baseURL + accept_url);
    const before = await context.request.get(baseURL + "/api/v1/relations");
    assert.equal(before.status(), 200);
    assert.equal((await before.json()).relations?.length ?? 0, 0);
    await mailTab.getByRole("button", { name: "Принять приглашение", exact: true }).click();
    await expect(mailTab).toHaveURL(baseURL + "/dashboard");
    const after = await context.request.get(baseURL + "/api/v1/relations");
    assert.equal(after.status(), 200);
    const { relations } = await after.json();
    assert.equal(relations.length, 1);
    assert.equal(relations[0].tutor_id, tutor.id);
    assert.equal(relations[0].status, "active");
  } finally {
    await context.close();
  }
}

test("email confirmation: public students and invited tutors confirm and log in", { skip: !baseURL || !mailURL, timeout: 120000 }, async t => {
  await mkdir(dir, { recursive: true });
  const browser = await chromium.launch({
    headless: true,
    ...(process.env.REPET_CHROME_PATH ? { executablePath: process.env.REPET_CHROME_PATH } : {})
  });
  t.after(() => browser.close());

  for (const role of ["student", "tutor"]) {
    const context = await browser.newContext({ viewport: { width: 375, height: 900 } });
    const page = await context.newPage();
    const email = `verify-${role}-${crypto.randomUUID()}@example.test`;
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    const invitation = role === "tutor" ? await issueTutorInvitation(baseURL, email) : null;
    if (invitation) {
      await page.goto(invitation.href);
      await page.getByRole("link", { name: "Регистрация", exact: true }).click();
    } else {
      await page.goto(baseURL + "/register");
    }
    await expect(page.getByRole("button", { name: "Я учитель", exact: true })).toHaveCount(0);
    await submitRegistration(page, email);
    assert.equal((await context.request.get(baseURL + "/api/v1/dashboard")).status(), 403);
    const mailTab = await context.newPage();
    mailTab.on("pageerror", e => errors.push(e.message));
    await confirmInBrowser(mailTab, email);
    assert.equal((await context.request.get(baseURL + "/api/v1/dashboard")).status(), 200);
    const getAccount = async () => (await context.request.get(baseURL + "/api/v1/me")).json();
    assert.equal((await getAccount()).role, "student");
    assert.equal(await mailTab.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await mailTab.screenshot({ path: dir + `verified-${role}-375.png`, fullPage: true });
    if (invitation) {
      await mailTab.getByRole("button", { name: "Вернуться к приглашению", exact: true }).click();
      await expect(mailTab).toHaveURL(baseURL + "/tutor-invite");
      assert.equal((await getAccount()).role, "student");
      await mailTab.getByRole("button", { name: "Принять приглашение", exact: true }).click();
      await expect(mailTab).toHaveURL(baseURL + "/dashboard");
      assert.equal((await getAccount()).role, "tutor");
    } else {
      await mailTab.getByRole("button", { name: "Открыть кабинет", exact: true }).click();
    }
    await expect(mailTab.getByRole("heading", { name: /Добрый день/ })).toBeVisible();
    await context.request.post(baseURL + "/api/v1/auth/logout", { data: {} });
    await page.goto(baseURL + "/login");
    await page.getByLabel("Электронная почта", { exact: true }).fill(email);
    await page.getByLabel("Пароль", { exact: true }).fill("MailBrowser123!");
    await page.getByRole("button", { name: "Войти", exact: true }).click();
    await expect(page).toHaveURL(baseURL + "/dashboard");
    assert.deepEqual(errors, []);
    if (role === "tutor") {
      await t.test("a new student returns from the email tab and accepts the original invitation", async () => {
        await acceptInvitationAfterVerification(browser, context.request);
      });
    }
    await context.close();
  }
});

test("verification errors, cooldown and direct workspace access remain safe",{skip:!baseURL||!mailURL,timeout:90000},async t=>{
 await mkdir(dir,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REPET_CHROME_PATH?{executablePath:process.env.REPET_CHROME_PATH}:{})}),api=await request.newContext({baseURL});t.after(async()=>{await browser.close();await api.dispose();});
 const email = `mail-errors-${crypto.randomUUID()}@example.test`;
 const registration = await api.post("/api/v1/auth/register", {
   data: { display_name: "Проверка ошибок почты", email, password: "MailBrowser123!", accept_terms: true }
 });
 assert.equal(registration.status(), 201);
 const account = await registration.json();
 assert.equal(account.user.email_verification_required, true);
 assert.equal(account.verification_email_queued, true);
 // Registration only queues the message. The cooldown starts when the worker creates the token.
 await confirmationLink(baseURL, email);
 const context=await browser.newContext({storageState:await api.storageState(),viewport:{width:375,height:900}}),page=await context.newPage(),errors=[];page.on("pageerror",error=>errors.push(error.message));
 const alert=page.locator(".auth-card").getByRole("alert");
 await page.goto(baseURL+"/verify-email?sent=0");await expect(alert).toContainText("Запросите письмо для подтверждения почты");
 const resend=page.getByRole("button",{name:"Отправить письмо ещё раз",exact:true});await expect(resend).toBeEnabled();
 await page.route("**/api/v1/auth/verification-email",route=>route.fulfill({status:503,contentType:"application/json",body:JSON.stringify({error:{code:"mail_unavailable",message:"SMTP unavailable"}})}));await resend.click();await expect(alert).toContainText("Не удалось отправить письмо");await expect(page.getByText("Письмо отправлено. Ссылка действует один час.",{exact:true})).toHaveCount(0);await page.unroute("**/api/v1/auth/verification-email");
 const [response] = await Promise.all([
   page.waitForResponse(r => r.url() === baseURL + "/api/v1/auth/verification-email" && r.request().method() === "POST"),
   resend.click()
 ]);
 assert.equal(response.status(), 409);
 await expect(alert).toContainText("Подождите минуту");
 await expect(page.getByRole("button", { name: /Повторить через/ })).toBeDisabled();
 await page.goto(baseURL+"/verify-email#token="+"a".repeat(43));await page.getByRole("button",{name:"Подтвердить электронную почту",exact:true}).click();await expect(alert).toContainText("Ссылка недействительна");assert.equal((await api.get("/api/v1/dashboard")).status(),403);
 for (const width of [320, 375]){await page.setViewportSize({width,height:900});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);await page.screenshot({path:dir+`verification-error-${width}.png`,fullPage:true});}
 await page.goto(baseURL+"/dashboard");await expect(page).toHaveURL(/\/verify-email$/);await expect(page.getByRole("heading",{name:"Подтвердите почту",exact:true})).toBeVisible();assert.deepEqual(errors,[]);
});
