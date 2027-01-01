import test from "node:test";
import { registerFixture } from "./auth-fixtures.mjs";
import assert from "node:assert/strict";
import {createRequire} from "node:module";
import {mkdir,readFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";
const {chromium,request,expect:baseExpect}=createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE||"playwright/test"),expect=baseExpect.configure({timeout:30000});
const baseURL=process.env.REPET_E2E_URL||"http://127.0.0.1:3020",artifacts=fileURLToPath(new URL("../../../tmp/integrated-tools/",import.meta.url));

test("teacher tools: linked planner/calendar, private chat attachments and HTML-to-native workflow",{timeout:240000},async t=>{
 await mkdir(artifacts,{recursive:true});const browser=await chromium.launch({headless:true,...(process.env.REPET_CHROME_PATH?{executablePath:process.env.REPET_CHROME_PATH}:{})}),teacher=await request.newContext({baseURL}),student=await request.newContext({baseURL}),other=await request.newContext({baseURL});
 t.after(async()=>{await browser.close();for(const api of[teacher,student,other])await api.dispose();});
 async function call(api,method,path,data,status=200){const response=await api.fetch(path,{method,...(data?{data}:{})});assert.equal(response.status(),status,`${path}: ${await response.text()}`);return response.json();}
 const unique=crypto.randomUUID(),users=[];for(const[i,api]of[teacher,student,other].entries())users.push((await registerFixture(api, baseURL, {email:`integrated-${i}-${unique}@example.test`,display_name:i===0?"Учитель интеграции":i===1?"Александра Константинопольская-Рождественская":"Другой преподаватель",role:i===1?"student":"tutor",password:"IntegratedBrowser123!",accept_terms:true})).user);
 const invitation=await call(teacher,"POST","/api/v1/invitations",{student_email:users[1].email},201);await call(student,"POST",`/api/v1/invitations/${invitation.token}/accept`,{},201);
 const conv=(await call(student,"GET","/api/v1/messages/conversations")).conversations[0],chat=`/api/v1/messages/conversations/${conv.id}`;
 const course=await call(teacher,"POST","/api/v1/catalog/courses",{title:"Интеграционный курс",description:"",track:"school",grade_min:5,grade_max:6,difficulty:1,visibility:"linked_students"},201);await call(teacher,"POST",`/api/v1/catalog/courses/${course.id}/publish`,{});
 const topic=await call(teacher,"POST",`/api/v1/catalog/courses/${course.id}/topics`,{title:"Дроби",description:"",parent_id:null,position:0},201);await call(teacher,"POST",`/api/v1/catalog/topics/${topic.id}/publish`,{});
 const lesson=await call(teacher,"POST",`/api/v1/catalog/courses/${course.id}/lessons`,{topic_id:topic.id,title:"Урок для переписки",summary:"",content:"Рассмотрим дроби",track:"school",grade_min:5,grade_max:6,difficulty:1},201);
 const exercise=await call(teacher,"POST",`/api/v1/catalog/lessons/${lesson.id}/exercises`,{expected_revision:lesson.draft_revision,request_nonce:crypto.randomUUID(),kind:"numeric",prompt:"Сколько будет 6 × 7?",options:[],difficulty:1,position:0,answer_key:{answer:"42",explanation:"6 × 7 = 42",hints:[]}},201);await call(teacher,"POST",`/api/v1/catalog/lessons/${lesson.id}/publish`,{expected_revision:exercise.draft_revision});
 const assignment=await call(teacher,"POST","/api/v1/assignments",{student_id:users[1].id,title:"Проверяем задание в чате",subject:"Математика",topic:"Дроби",body:"Вычислите 1/2 + 1/2",due_at:new Date(Date.now()+86400000*4).toISOString(),max_score:10},201);
 const tc=await browser.newContext({storageState:await teacher.storageState(),viewport:{width:1440,height:1000}}),sc=await browser.newContext({storageState:await student.storageState(),viewport:{width:375,height:900},isMobile:true,hasTouch:true}),tp=await tc.newPage(),sp=await sc.newPage(),errors=[];for(const p of[tp,sp])p.on("pageerror",e=>errors.push(e.message));
 await tp.goto(baseURL+"/dashboard");await expect(tp.getByRole("navigation",{name:"Инструменты преподавателя"}).getByRole("link")).toHaveCount(8);
 for(const width of[320,375,768,1440]){await tp.setViewportSize({width,height:1000});await tp.evaluate(()=>scrollTo({top:0,left:0,behavior:"instant"}));assert.equal(await tp.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,`teacher home overflow ${width}`);await tp.screenshot({path:artifacts+`teacher-${width}.png`,fullPage:true});}
 for(const [label,title]of[["Библиотека","Библиотека"],["Импорт PDF","Импорт PDF"],["Банк упражнений","Банк упражнений"],["Пробники","Тренировки и пробники"],["Успеваемость","Успеваемость учеников"],["Повторение","Повторение учеников"],["Семья","Семья"]]){await tp.goto(baseURL+"/dashboard");await tp.getByRole("navigation",{name:"Инструменты преподавателя"}).getByRole("link",{name:label,exact:true}).click();await expect(tp.getByRole("heading",{name:title,exact:true}).first()).toBeVisible();}
 await tp.goto(baseURL+"/dashboard");await tp.getByRole("link",{name:"Ученики и план",exact:true}).click();await tp.getByRole("button",{name:"Добавить ученика",exact:true}).first().click();let dialog=tp.getByRole("dialog");await dialog.getByLabel("Аккаунт ученика",{exact:true}).selectOption({label:users[1].display_name});await dialog.getByLabel("Класс / предмет").fill("Дроби из рабочего плана");await dialog.getByRole("button",{name:"Сохранить ученика",exact:true}).click();await expect(dialog).toHaveCount(0);
 const day=new Date(Date.now()+2*86400000),date=day.toISOString().slice(0,10),weekday=day.getUTCDay()||7;
 await tp.getByRole("tab",{name:/Типовая неделя/}).click();await tp.getByRole("button",{name:"Добавить занятие",exact:true}).click();dialog=tp.getByRole("dialog");await dialog.getByLabel("День недели").selectOption(String(weekday));await dialog.getByLabel("Начало",{exact:true}).fill("10:00");await dialog.getByRole("button",{name:"Сохранить занятие",exact:true}).click();await expect(dialog).toHaveCount(0);
 await tp.getByLabel("Перенести с даты").fill(date);
 await tp.getByLabel("Перенести по дату").fill(date);
 const publishButton=tp.getByRole("button",{name:"Перенести в календарь",exact:true});
 const publishStatus=tp.locator(".planner-calendar-publish [role=status]");
 await publishButton.click();
 await expect(publishStatus).toContainText("Создано: 1");
 const [repeatPublish]=await Promise.all([
  tp.waitForResponse(response=>response.request().method()==="POST"&&new URL(response.url()).pathname==="/api/v1/tutor-planner/calendar"),
  publishButton.click(),
 ]);
 assert.equal(repeatPublish.status(),200);
 const calendarFrom=new Date(`${date}T00:00:00Z`);
 const calendarTo=new Date(calendarFrom.getTime()+86400000);
 const calendarQuery=new URLSearchParams({from:calendarFrom.toISOString(),to:calendarTo.toISOString()});
 assert.equal((await call(student,"GET",`/api/v1/calendar/lessons?${calendarQuery}`)).lessons.length,1);
 for(const width of[320,375,768,1440]){await tp.setViewportSize({width,height:1000});await tp.evaluate(()=>scrollTo({top:0,left:0,behavior:"instant"}));assert.equal(await tp.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,`planner overflow ${width}`);await tp.screenshot({path:artifacts+`planner-${width}.png`,fullPage:true});}
 await sp.goto(baseURL+`/calendar?view=day&date=${date}`);await expect(sp.getByText("Дроби из рабочего плана",{exact:true}).first()).toBeVisible();
 await tp.goto(baseURL+`/messages?conversation=${conv.id}`);await sp.goto(baseURL+`/messages?conversation=${conv.id}`);
 const filename="Разбор_задания_с_длинным_названием_для_проверки_переноса_текста.txt",fileText="Текстовый разбор\n1/2 + 1/2 = 1";
 await tp.getByRole("button",{name:"Добавить вложение",exact:true}).click();await tp.getByLabel("Файл",{exact:true}).setInputFiles({name:filename,mimeType:"text/plain",buffer:Buffer.from(fileText)});await expect(tp.locator(".chat-selected-attachment")).toContainText(filename);await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();await expect(sp.getByText(filename,{exact:true})).toBeVisible();const downloadEvent=sp.waitForEvent("download");await sp.getByRole("button",{name:"Скачать файл",exact:true}).click();const downloaded=await downloadEvent;assert.equal(downloaded.suggestedFilename(),filename);assert.equal(await readFile(await downloaded.path(),"utf8"),fileText);
 const received=(await call(student,"GET",chat)).messages.find(m=>m.attachment?.kind==="file");await call(other,"GET",`${chat}/files/${received.attachment.id}`,null,404);
 const imageName = "Проверка.png";
 const buffer = await tp.locator(".chat-head").first().screenshot();
 await tp.getByRole("button",{name:"Добавить вложение",exact:true}).click();
 await tp.getByLabel("Файл",{exact:true}).setInputFiles({name:imageName, mimeType:"image/png", buffer});
 await expect(tp.locator(".chat-selected-attachment")).toContainText(imageName);
 await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();
 await sp.getByRole("button",{name:"Посмотреть изображение", exact:true}).click();
 const image = sp.getByRole("img",{name:imageName,exact:true});
 await expect.poll(() => image.evaluate(node => node.naturalWidth)).toBeGreaterThan(0);
 assert.equal(await sp.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
 await sp.getByRole("button",{name:"Скрыть изображение",exact:true}).click();
 await expect(image).toHaveCount(0);
 async function attach(kind,title){await tp.getByRole("button",{name:"Добавить вложение",exact:true}).click();await tp.getByRole("group",{name:"Тип вложения"}).getByRole("button",{name:kind,exact:true}).click();await tp.locator(".chat-reference-list").getByRole("button",{name:title,exact:true}).click();await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();}
 await attach("Задание",assignment.title);await expect(sp.getByRole("button",{name:"Посмотреть задание",exact:true})).toBeVisible();await sp.getByRole("button",{name:"Посмотреть задание",exact:true}).click();await expect(sp.locator(".chat-assignment-preview")).toContainText("Вычислите 1/2 + 1/2");
 await attach("Урок","Урок для переписки");await expect(sp.getByRole("link",{name:"Открыть урок",exact:true})).toHaveAttribute("href",`/tasks/library/${lesson.id}`);
 for(const width of[320,375,768,1440]){await sp.setViewportSize({width,height:900});await sp.evaluate(()=>scrollTo({top:0,left:0,behavior:"instant"}));assert.equal(await sp.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,`chat overflow ${width}`);await sp.screenshot({path:artifacts+`chat-${width}.png`,fullPage:true});}
 await sp.getByRole("link",{name:"Перейти к заданию",exact:true}).click();await sp.getByRole("textbox",{name:"Ответ",exact:true}).fill("1");await sp.getByRole("button",{name:"Отправить на проверку",exact:true}).click();await expect(sp.getByText("Работа отправлена преподавателю",{exact:true})).toBeVisible();
 await tp.goto(baseURL+"/dashboard");await tp.getByRole("button",{name:"Открыть уведомления",exact:true}).click();await tp.getByRole("region",{name:"Уведомления",exact:true}).getByRole("link").filter({hasText:"Работа отправлена"}).click();await expect(tp.getByRole("heading",{name:assignment.title,exact:true})).toBeVisible();await tp.getByRole("spinbutton",{name:"Баллы",exact:true}).fill("10");await tp.getByRole("textbox",{name:"Комментарий преподавателя",exact:true}).fill("Верно, хорошая работа.");await tp.getByRole("button",{name:"Принять",exact:true}).click();await expect(tp.getByText("Оценка: 10 / 10",{exact:true})).toBeVisible();
 await sp.goto(baseURL+"/dashboard");await sp.getByRole("button",{name:"Открыть уведомления",exact:true}).click();await sp.getByRole("region",{name:"Уведомления",exact:true}).getByRole("link").filter({hasText:"Проверка задания"}).click();await expect(sp.getByText("Оценка: 10 / 10",{exact:true})).toBeVisible();
 await tp.goto(baseURL+"/tasks/library/html/import");
 await expect(tp.getByLabel("Курс",{exact:true})).toHaveValue(course.id);
 await tp.getByLabel("HTML-файл",{exact:true}).setInputFiles({name:"fixture.html",mimeType:"text/html",buffer:Buffer.from("<!doctype html><html lang='ru'><head><title>Чётность</title></head><body><h1>Чётность</h1><p>Разделите восемь предметов на пары.</p></body></html>")});
 await tp.getByLabel("Название",{exact:true}).fill("Чётность");
 await tp.getByLabel("Подтверждаю право загрузить этот материал").check();
 await tp.getByRole("button",{name:"Сохранить и просмотреть",exact:true}).click();
 await expect(tp).toHaveURL(/\/tasks\/library\/html\/[0-9a-f-]+$/);
 await tp.getByRole("button",{name:"Конвертировать в упражнения",exact:true}).click();
 await expect(tp).toHaveURL(/\/tasks\/library\/[0-9a-f-]+\/edit$/);
 await expect(tp.getByRole("heading",{name:/Редакт/}).first()).toBeVisible();
 const convertedID=new URL(tp.url()).pathname.split("/").at(-2),convertedPath=`/api/v1/catalog/lessons/${convertedID}`;
 const converted=await call(teacher,"GET",convertedPath);
 const convertedExercise=await call(teacher,"POST",convertedPath+"/exercises",{expected_revision:converted.draft_revision,request_nonce:crypto.randomUUID(),kind:"numeric",prompt:"Сколько пар можно составить из 8 одинаковых предметов?",options:[],difficulty:1,position:0,answer_key:{answer:"4",explanation:"Каждая пара содержит 2 предмета: 8 / 2 = 4.",hints:[]}},201);await call(teacher,"POST",convertedPath+"/publish",{expected_revision:convertedExercise.draft_revision});
 const convertedAssignment=await call(teacher,"POST","/api/v1/assignments/material",{request_id:crypto.randomUUID(),student_id:users[1].id,lesson_id:convertedID,mode:"practice",due_at:new Date(Date.now()+86400000*3).toISOString()},201);
 await sp.setViewportSize({width:375,height:900});await sp.goto(baseURL+`/tasks/${convertedAssignment.id}`);await sp.getByRole("button",{name:"Начать выполнение",exact:true}).click();await sp.getByRole("button",{name:"Продолжить",exact:true}).click();await sp.getByRole("textbox",{name:"Число или дробь",exact:true}).fill("4");await sp.getByRole("button",{name:"Проверить ответ",exact:true}).click();await expect(sp.locator(".engine-status")).toHaveText("Верно");await sp.getByRole("button",{name:"Завершить урок",exact:true}).click();await expect(sp.getByRole("heading",{name:"Урок завершён",exact:true})).toBeVisible();
 const now=new Date(),from=new Date(now.getTime()-86400000).toISOString().slice(0,10),to=new Date(now.getTime()+86400000).toISOString().slice(0,10),analytics=await call(teacher,"GET",`/api/v1/learning-analytics/${users[1].id}?from=${from}&to=${to}`);assert.equal(analytics.summary.correct,1);assert.equal(analytics.summary.attempts,1);
 assert.deepEqual(errors,[]);
});
