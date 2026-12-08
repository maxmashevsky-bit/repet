import test from "node:test";
import { registerFixture } from "./auth-fixtures.mjs";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";

const require=createRequire(import.meta.url);
const {chromium,request,expect:baseExpect}=require(process.env.REPET_PLAYWRIGHT_MODULE||"playwright/test");
const expect=baseExpect.configure({timeout:15000});
const baseURL=process.env.REPET_E2E_URL||"http://127.0.0.1:3005";
const artifacts=fileURLToPath(new URL("../../../tmp/task05-learning/",import.meta.url));
test("learning: three answers survive a closed tab, pinned version, hints, history and manual review",{timeout:180000},async(t)=>{
 await mkdir(artifacts,{recursive:true});
 const browser=await chromium.launch({headless:true,...(process.env.REPET_CHROME_PATH?{executablePath:process.env.REPET_CHROME_PATH}:{})});
 const teacher=await request.newContext({baseURL}),student=await request.newContext({baseURL});
 let page;
 t.after(async()=>{try{if(page&&!page.isClosed())await page.screenshot({path:artifacts+"final.png",fullPage:true});}finally{await browser.close();await teacher.dispose();await student.dispose();}});
 async function call(api,method,url,data,status=200){const r=await api.fetch(url,{method,...(data?{data}:{})});assert.equal(r.status(),status,`${url}: ${await r.text()}`);return r.json();}
 const suffix=crypto.randomUUID();
 for(const [api,role]of [[teacher,"tutor"],[student,"student"]])await registerFixture(api, baseURL, {email:`${role}-${suffix}@example.test`,display_name:role==="tutor"?"Преподаватель прогресса":"Ученик прогресса",role,password:"LearningTest123!",accept_terms:true});
 const {email}=await call(student,"GET","/api/v1/me");
 const invite=await call(teacher,"POST","/api/v1/invitations",{student_email:email},201);await call(student,"POST",`/api/v1/invitations/${invite.token}/accept`,{},201);
 const base="/api/v1/catalog";
 const c=await call(teacher,"POST",base+"/courses",{title:"Продолжаем учиться",track:"school",grade_min:1,grade_max:11,difficulty:1,visibility:"linked_students"},201);
 const topic=await call(teacher,"POST",`${base}/courses/${c.id}/topics`,{title:"Сохранение результата",position:0},201);
 const input={topic_id:topic.id,title:"Пять шагов",content:"Первоначальный текст урока.",track:"school",grade_min:1,grade_max:11,difficulty:1};
 const lesson=await call(teacher,"POST",`${base}/courses/${c.id}/lessons`,input,201),lp=`${base}/lessons/${lesson.id}`;
 const exercises=[];
 for(let i=0;i<5;i++)exercises.push(await call(teacher,"POST",lp+"/exercises",{expected_revision:exercises.at(-1)?.draft_revision??lesson.draft_revision,request_nonce:crypto.randomUUID(),kind:i===4?"long_text":"numeric",prompt:i===4?"Объясните ход решения.":`Введите ${i+1}.`,difficulty:1,position:i,options:[],answer_key:{answer:String(i+1),explanation:"PRIVATE-ANSWER",hints:i===0?["RepetHint: начни с единицы.","RepetHint: ещё одна подсказка."]:[]}},201));
 await call(teacher,"POST",`${base}/courses/${c.id}/publish`,{});await call(teacher,"POST",`${base}/topics/${topic.id}/publish`,{});await call(teacher,"POST",lp+"/publish",{expected_revision:exercises.at(-1).draft_revision});
 const context=await browser.newContext({storageState:await student.storageState(),viewport:{width:1440,height:1000}});
 const errors=[],keyRequests=[];function watch(p){p.on("pageerror",e=>errors.push(e.message));p.on("request",r=>{if(r.url().includes("answer-keys"))keyRequests.push(r.url());});}
 page=await context.newPage();watch(page);const url=`${baseURL}/tasks/library/${lesson.id}`;await page.goto(url);
 const player=()=>page.getByRole("region",{name:"Прохождение урока"});
 const next=async number=>{
  await page.getByRole("button",{name:"Продолжить",exact:true}).click();
  await expect(page.locator(".player-step-heading")).toHaveText(`Задача ${number}`);
 };
 const select=async number=>{
  await page.getByRole("navigation",{name:"Шаги урока"}).getByRole("button",{name:new RegExp(`Задача ${number}$`)}).click();
  await expect(page.locator(".player-step-heading")).toHaveText(`Задача ${number}`);
 };
 const solve=async(answer,status="Верно")=>{
  const region=page.locator(".engine-exercise");
  await region.getByRole("textbox").fill(answer);
  await region.getByRole("button",{name:status.startsWith("Требует")?"Отправить преподавателю":"Проверить ответ",exact:true}).click();
  await expect(region.locator(".engine-status")).toHaveText(status);
 };
 await page.getByRole("button",{name:"Начать урок",exact:true}).click();await next(1);
 await expect(page.locator("body")).not.toContainText("RepetHint:");
 const originalRun=await player().getAttribute("data-learning-id");
 await solve("9","Неверно");await page.getByRole("button",{name:"Подсказка 0 / 2",exact:true}).click();await expect(page.getByText("RepetHint: начни с единицы.",{exact:false})).toBeVisible();
 await solve("1");await next(2);await solve("2");await next(3);await solve("3");
 await next(4);await page.close();
 // A new publication must not replace the learner's unfinished version.
 const updated=await call(teacher,"PUT",lp,{...input,content:"Новая версия урока.",expected_revision:exercises.at(-1).draft_revision});
 const updatedExercise=await call(teacher,"PUT",lp+`/exercises/${exercises[3].id}`,{expected_revision:updated.draft_revision,kind:"numeric",prompt:"Введите 40.",difficulty:1,position:3,options:[],answer_key:{answer:"40"}});
 await call(teacher,"POST",lp+"/publish",{expected_revision:updatedExercise.draft_revision});
 page=await context.newPage();watch(page);await page.goto(url);
 await expect(player()).toHaveAttribute("data-learning-id",originalRun);
 await expect(page.locator(".player-step-heading")).toHaveText("Задача 4");
 const nav=page.getByRole("navigation",{name:"Шаги урока"});
 await nav.getByRole("button",{name:/Объяснение/}).click();await expect(page.locator(".material-prose")).toHaveText(input.content);
 for(let i=1;i<=3;i++){
  await select(i);
  await expect(page.locator(".engine-exercise").getByRole("textbox")).toHaveValue(String(i));
  await expect(page.locator(".engine-status")).toHaveText("Верно");
 }
 await select(4);await expect(page.locator(".engine-exercise")).toContainText("Введите 4.");await solve("4");
 await next(5);await solve("Подробное решение ученика.","Требует проверки преподавателем");
 await page.getByRole("button",{name:"Завершить урок",exact:true}).click();await expect(page.getByRole("heading",{name:"Урок завершён",exact:true})).toBeVisible();
 const history=page.locator(".learning-history").first();await expect(history.locator(".learning-history-item")).toHaveCount(6);await expect(history).toContainText("Неверно");await expect(history).toContainText("Подсказок: 1");
 const attempts=await call(teacher,"GET",lp+"/attempts?limit=100&offset=0");const manual=attempts.items.find(a=>a.kind==="long_text");assert.ok(manual);
 await call(teacher,"PUT",lp+`/attempts/${manual.id}/review`,{status:"correct",feedback:"Решение принято."});await page.getByRole("button",{name:"Обновить результаты",exact:true}).click();
 await expect(page.locator(".learning-counts div").filter({hasText:"Верно"}).locator("dd")).toHaveText("5");
 await page.screenshot({path:artifacts+"completed-desktop.png",fullPage:true});
 await page.setViewportSize({width:375,height:900});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);await page.screenshot({path:artifacts+"completed-mobile.png",fullPage:true});
 await page.getByRole("button",{name:"Пройти ещё раз",exact:true}).click();
 await expect(player()).toBeVisible();await expect(player()).not.toHaveAttribute("data-learning-id",originalRun);
 await expect(page.locator(".material-prose")).toHaveText("Новая версия урока.");
 const restarted=await call(student,"GET",lp+"/learning-attempts/current");
 assert.equal(restarted.attempt.answered_exercises,0);
 const savedAnswers=await call(student,"GET",lp+`/learning-attempts/${originalRun}/answers?limit=20&offset=0`);
 assert.ok(savedAnswers.items.some(answer=>answer.answer.value==="Подробное решение ученика."));
 await expect(page.locator("body")).not.toContainText("PRIVATE-ANSWER");
 assert.deepEqual(errors,[]);assert.deepEqual(keyRequests,[]);
});
