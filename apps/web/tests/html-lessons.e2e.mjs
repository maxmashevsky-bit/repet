import test from "node:test";
import { registerFixture } from "./auth-fixtures.mjs";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {mkdir} from "node:fs/promises";
import {fileURLToPath} from "node:url";
const require=createRequire(import.meta.url);
const {chromium,request,expect:baseExpect}=require(process.env.REPET_PLAYWRIGHT_MODULE||"playwright/test");
const expect=baseExpect.configure({timeout:20000});
const baseURL=process.env.REPET_E2E_URL||"http://127.0.0.1:3010";
const artifacts=fileURLToPath(new URL("../../../tmp/html08/",import.meta.url));

test("HTML upload, opaque-origin execution, publication, assignment snapshot and manual conversion",{timeout:240000},async(t)=>{
 await mkdir(artifacts,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REPET_CHROME_PATH?{executablePath:process.env.REPET_CHROME_PATH}:{})});
 const teacher=await request.newContext({baseURL}),student=await request.newContext({baseURL});
 t.after(async()=>{await browser.close();await teacher.dispose();await student.dispose();});
 const call=async(api,method,path,data,status=200)=>{const r=await api.fetch(path,{method,...(data?{data}:{})});assert.equal(r.status(),status,`${path}: ${await r.text()}`);return r.json();};
 const unique=crypto.randomUUID();
 for(const [api,role,name] of [[teacher,"tutor","Преподаватель HTML"],[student,"student","Ученик HTML"]])await registerFixture(api, baseURL, {email:`${role}-${unique}@example.test`,display_name:name,password:"HTMLLessonTest123!",role,accept_terms:true});
 const user=await call(student,"GET","/api/v1/me"),inv=await call(teacher,"POST","/api/v1/invitations",{student_email:user.email},201);await call(student,"POST",`/api/v1/invitations/${inv.token}/accept`,{},201);
 const course=await call(teacher,"POST","/api/v1/catalog/courses",{title:"Мои HTML-уроки",description:"Собственные материалы",track:"school",grade_min:5,grade_max:7,difficulty:1,visibility:"linked_students"},201);
 const topic=await call(teacher,"POST",`/api/v1/catalog/courses/${course.id}/topics`,{title:"Сложение",position:0},201);
 const source=`<!doctype html><html lang="ru"><head><meta charset="utf-8"><title>Сложение без выхода из Репет</title><meta name="description" content="Собственная демонстрация"><style>body{font-family:Arial;margin:20px;color:#274c3a}button{padding:14px;font-size:18px}pre{white-space:pre-wrap;word-break:break-word}</style></head><body><h1>Сложение 5 + 2</h1><button id="counter" onclick="this.textContent=String(Number(this.textContent)+1)">0</button><pre id="security">Проверка изоляции</pre><script>const state={};try{parent.document.body;state.parentBlocked=false}catch{state.parentBlocked=true}try{document.cookie;state.cookieBlocked=false}catch{state.cookieBlocked=true}try{localStorage.setItem('attack','x');state.storageBlocked=false}catch{state.storageBlocked=true}state.popupBlocked=window.open('https://example.test')===null;parent.postMessage({type:'exercise-result',correct:true,score:100},'*');fetch('${baseURL}/api/v1/me',{credentials:'include'}).then(()=>{state.fetchBlocked=false}).catch(()=>{state.fetchBlocked=true}).finally(()=>{document.getElementById('security').textContent=JSON.stringify(state)});</script></body></html>`;
 const uploadSource="\uFEFF"+source;
 const context=await browser.newContext({storageState:await teacher.storageState(),viewport:{width:1440,height:1000}}),page=await context.newPage();
 await page.addInitScript(() => {
  if (window !== window.top) return;
  window.lessonPolicyViolations = [];
  window.addEventListener("securitypolicyviolation", event => {
   window.lessonPolicyViolations.push({directive:event.effectiveDirective, blocked:event.blockedURI, disposition:event.disposition});
  });
 });
 const errors=[];page.on("pageerror",e=>errors.push(e.message));
 await page.goto(baseURL+"/tasks/library");await page.getByRole("link",{name:"HTML-уроки",exact:true}).click();await page.getByRole("link",{name:"Импорт HTML",exact:true}).first().click();
 await page.getByLabel("HTML-файл",{exact:true}).setInputFiles({name:"math-demo.html",mimeType:"text/html",buffer:Buffer.from(uploadSource)});
 await page.getByLabel("Курс",{exact:true}).selectOption(course.id);await page.getByLabel("Тема",{exact:true}).selectOption(topic.id);await page.getByLabel("Класс от",{exact:true}).selectOption("5");await page.getByLabel("Класс до",{exact:true}).selectOption("7");await page.getByRole("checkbox",{name:"Подтверждаю право загрузить этот материал"}).check();await page.getByRole("button",{name:"Сохранить и просмотреть",exact:true}).click();
 await expect(page).toHaveURL(/\/tasks\/library\/html\/[a-f0-9-]{36}$/);const lessonID=new URL(page.url()).pathname.split("/").at(-1);
 await expect(page.getByRole("heading",{name:"Сложение без выхода из Репет",exact:true})).toBeVisible();const imported=await call(teacher,"GET",`/api/v1/html-lessons/${lessonID}`);const original=await call(teacher,"GET",`/api/v1/html-lessons/${lessonID}/source?version_id=${imported.version.id}`);assert.equal(original.source,uploadSource);
 const frame=page.frameLocator(".html-lesson-frame");await expect(frame.locator("#security")).toContainText('"fetchBlocked":true');const security=JSON.parse(await frame.locator("#security").textContent());assert.deepEqual(security,{parentBlocked:true,cookieBlocked:true,storageBlocked:true,popupBlocked:true,fetchBlocked:true});
 await expect(page.locator(".html-lesson-frame")).toHaveAttribute("sandbox","allow-scripts");assert.notEqual(new URL(await page.locator(".html-lesson-frame").getAttribute("src")).hostname,new URL(baseURL).hostname);
 await frame.locator("#counter").click();await expect(frame.locator("#counter")).toHaveText("1");await call(student,"GET",`/api/v1/html-lessons/${lessonID}`,null,404);
 assert.deepEqual(await page.evaluate(() => window.lessonPolicyViolations), []);
 await page.getByRole("checkbox",{name:"Материал и права использования проверены мной"}).check();await page.getByRole("button",{name:"Опубликовать",exact:true}).click();await expect(page.getByRole("heading",{name:"Назначить опубликованную версию"})).toBeVisible();
 await page.getByLabel("Ученик для HTML-урока").selectOption(user.id);await page.getByLabel("Срок сдачи",{exact:true}).fill(new Date(Date.now()+2*86400000).toISOString().slice(0,16));await page.getByRole("button",{name:"Назначить HTML-урок",exact:true}).click();const link=page.getByRole("link",{name:"Открыть назначение",exact:true});await expect(link).toBeVisible();const assignmentPath=await link.getAttribute("href"),assignmentID=assignmentPath.split("/").at(-1);
 const before=await call(student,"GET",`/api/v1/assignments/${assignmentID}`);assert.ok(before.html);const versionID=before.html.version_id;
 await page.evaluate(()=>scrollTo(0,0));await page.screenshot({path:artifacts+"teacher-html-desktop.png",fullPage:true});
 const sc=await browser.newContext({storageState:await student.storageState(),viewport:{width:375,height:900},isMobile:true,hasTouch:true}),sp=await sc.newPage();await sp.goto(baseURL+"/tasks/library/html");await sp.getByRole("textbox",{name:"Название HTML-урока"}).fill("Сложение без выхода");await sp.getByRole("button",{name:"Найти",exact:true}).tap();await expect(sp.getByRole("link",{name:/Сложение без выхода из Репет/})).toBeVisible();
 await sp.goto(baseURL+assignmentPath);await expect(sp.frameLocator(".html-lesson-frame").locator("#counter")).toHaveText("0");await sp.frameLocator(".html-lesson-frame").locator("#counter").tap();await expect(sp.frameLocator(".html-lesson-frame").locator("#counter")).toHaveText("1");assert.equal(await sp.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);await sp.evaluate(()=>scrollTo(0,0));await sp.screenshot({path:artifacts+"student-html-mobile.png",fullPage:true});
 await sp.getByLabel("Комментарий к выполнению").fill("Я получил 7. Прошу проверить решение.");await sp.getByRole("button",{name:"Отправить на ручную проверку"}).tap();await expect(sp.getByText("Работа отправлена преподавателю",{exact:true})).toBeVisible();
 await page.getByRole("link",{name:"Новая версия",exact:true}).click();await page.getByLabel("HTML-файл",{exact:true}).setInputFiles({name:"math-demo-v2.html",mimeType:"text/html",buffer:Buffer.from(source.replaceAll("5 + 2","8 + 1"))});await page.getByLabel("Название",{exact:true}).fill("Новая версия HTML");await page.getByRole("checkbox",{name:"Подтверждаю право загрузить этот материал"}).check();await page.getByRole("button",{name:"Сохранить и просмотреть",exact:true}).click();await expect(page.getByRole("heading",{name:"Новая версия HTML",exact:true})).toBeVisible();await page.getByRole("checkbox",{name:"Материал и права использования проверены мной"}).check();await page.getByRole("button",{name:"Опубликовать",exact:true}).click();
 const after=await call(student,"GET",`/api/v1/assignments/${assignmentID}`);assert.equal(after.html.version_id,versionID);await sp.reload();await expect(sp.frameLocator(".html-lesson-frame").getByRole("heading",{name:"Сложение 5 + 2",exact:true})).toBeVisible();
 await page.getByRole("button",{name:"Конвертировать в упражнения",exact:true}).click();await expect(page).toHaveURL(/\/tasks\/library\/[a-f0-9-]{36}\/edit$/);const convertedID=new URL(page.url()).pathname.split("/").at(-2);const converted=await call(teacher,"GET",`/api/v1/catalog/lessons/${convertedID}`);assert.equal(converted.status,"draft");assert.equal(converted.version.exercises.length,0);assert.ok(!converted.version.content.includes("postMessage"));await call(teacher,"POST",`/api/v1/catalog/lessons/${convertedID}/publish`,{expected_revision:converted.draft_revision},422);
 const controlTitle = "Защищённая контрольная по сложению";
 const privateSource = "<!doctype html><html><head><title>Исходник</title></head><body>PRIVATE_HTML_BROWSER_SOURCE</body></html>";
 const protectedSource = await call(teacher, "POST", "/api/v1/html-lessons", {
  request_id:crypto.randomUUID(), course_id:course.id, topic_id:topic.id, title:controlTitle,
  filename:"control.html", source:privateSource, protected_assessment:true,
  track:"school", grade_min:5, grade_max:7, difficulty:1, rights_status:"own"
 }, 201);
 const sourcePath = `/api/v1/html-lessons/${protectedSource.id}`;
 assert.equal(protectedSource.protected_assessment,true);
 await call(teacher, "POST", `${sourcePath}/preview`, {version_id:protectedSource.version.id},422);
 await call(student, "GET", sourcePath,null,404);
 const control = await call(teacher,"POST",`${sourcePath}/convert`,{version_id:protectedSource.version.id},201);
 const catalogPath = `/api/v1/catalog/lessons/${control.id}`;
 const draft = await call(teacher, "GET", catalogPath);
 const answerKey = "66/99";
 const question = await call(teacher, "POST", `${catalogPath}/exercises`, {
  expected_revision:draft.draft_revision, request_nonce:crypto.randomUUID(), kind:"numeric",
  prompt:"Сколько будет две трети в виде дроби?", options:[], difficulty:1, position:0,
  answer_key:{answer:answerKey}
 }, 201);
 await call(teacher, "POST", `${catalogPath}/publish`, {expected_revision:question.draft_revision});
 const assignment = await call(teacher,"POST",`${sourcePath}/assign`,{
  request_id:crypto.randomUUID(), student_id:user.id, due_at:new Date(Date.now() + 2 * 86400000).toISOString()
 },201);
 const controlAssignmentID = assignment.id;
 const controlAssignmentPath = `/tasks/${controlAssignmentID}`;
 const resultsPath = `/api/v1/assignments/${controlAssignmentID}/learning-results`;
 const controlResults = await call(student, "GET", resultsPath);
 assert.equal(controlResults.assignment.material.mode,"exam");
 assert.doesNotMatch(JSON.stringify(controlResults), /PRIVATE_HTML_BROWSER_SOURCE|66\/99/);
 await sp.goto(baseURL + controlAssignmentPath);
 await sp.getByRole("button", {name:"Начать выполнение", exact:true}).tap();
 await sp.getByRole("button", {name:"Продолжить", exact:true}).tap();
 await sp.getByRole("textbox", {name:"Число или дробь", exact:true}).fill("2/3");
 await sp.getByRole("button", {name:"Сохранить ответ", exact:true}).tap();
 await expect(sp.locator(".engine-status")).toHaveText("Ответ сохранён");
 await expect(sp.getByRole("button", {name:"Разбор решения", exact:true})).toBeDisabled();
 await sp.getByRole("button", {name:"Завершить урок", exact:true}).tap();
 await expect(sp.getByRole("heading", {name:"Результаты", exact:true})).toBeVisible();
 const completedControl = await call(student, "GET", resultsPath);
 assert.equal(completedControl.state.attempt.correct_exercises,1);
 assert.doesNotMatch(JSON.stringify(completedControl), /PRIVATE_HTML_BROWSER_SOURCE|66\/99/);
 await expect(sp.locator(".html-lesson-frame")).toHaveCount(0);
 assert.deepEqual(errors,[]);
});
