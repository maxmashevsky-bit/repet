import test from "node:test";
import { registerFixture } from "./auth-fixtures.mjs";
import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {createRequire} from "node:module";
import {mkdir} from "node:fs/promises";
import {fileURLToPath} from "node:url";
const{chromium,request,expect:baseExpect}=createRequire(import.meta.url)(process.env.REPET_PLAYWRIGHT_MODULE||"playwright/test"),expect=baseExpect.configure({timeout:40000});
const baseURL=process.env.REPET_E2E_URL||"http://127.0.0.1:3020",dir=fileURLToPath(new URL("../../../tmp/messages15/",import.meta.url));
test("messages foundation: two clients poll, unread is per dialog, retries deduplicate and drafts stay in their chat",{timeout:240000},async t=>{
 await mkdir(dir,{recursive:true});const browser=await chromium.launch({headless:true,...(process.env.REPET_CHROME_PATH?{executablePath:process.env.REPET_CHROME_PATH}:{})}),teacher=await request.newContext({baseURL}),student=await request.newContext({baseURL}),other=await request.newContext({baseURL});t.after(async()=>{await browser.close();for(const api of[teacher,student,other])await api.dispose();});
 async function call(api,method,path,data,status=200){const res=await api.fetch(path,{method,...(data?{data}:{})});assert.equal(res.status(),status,`${method} ${path}: ${await res.text()}`);return res.json();}
 const token=crypto.randomUUID(),users=[];for(const[i,api]of[teacher,student,other].entries())users.push((await registerFixture(api, baseURL, {email:`messages-browser-${i}-${token}@example.test`,display_name:i===0?"Преподаватель сообщений":i===1?"Александра Константинопольская-Рождественская":"Второй ученик",role:i===0?"tutor":"student",password:"MessagesBrowser123!",accept_terms:true})).user);
 for(const[i,api]of[student,other].entries()){const inv=await call(teacher,"POST","/api/v1/invitations",{student_email:users[i+1].email},201);await call(api,"POST",`/api/v1/invitations/${inv.token}/accept`,{},201);}
 const a=(await call(student,"GET","/api/v1/messages/conversations")).conversations[0],b=(await call(other,"GET","/api/v1/messages/conversations")).conversations[0],path=`/api/v1/messages/conversations/${a.id}`;
 const sc=await browser.newContext({storageState:await student.storageState(),viewport:{width:375,height:900},isMobile:true,hasTouch:true}),tc=await browser.newContext({storageState:await teacher.storageState(),viewport:{width:1440,height:1000}}),sp=await sc.newPage(),tp=await tc.newPage(),errors=[];for(const p of[sp,tp])p.on("pageerror",e=>errors.push(e.message));
 await sp.goto(baseURL+"/messages");await expect(sp.getByRole("region",{name:"Активный чат"})).toBeHidden();await sp.locator(`.dialog-row[title="${users[0].display_name}"]`).tap();await expect(sp.locator(".message-feed")).toContainText("История пуста");await tp.goto(baseURL+`/messages?conversation=${a.id}`);const input=tp.getByRole("textbox",{name:"Сообщение",exact:true});await expect(input).toBeVisible();await input.fill("Здравствуйте! Повторим дроби.");await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();await expect(sp.locator(".bubble p")).toContainText(["Здравствуйте! Повторим дроби."]);await expect(sp).toHaveURL(baseURL+`/messages?conversation=${a.id}`);
 const pattern=url=>url.pathname===path;let lost=false;
 await tp.route(pattern,async route=>{if(route.request().method()==="POST"&&!lost){lost=true;await route.fetch();await route.abort("failed");}else await route.continue();});
 await input.fill("Проверка повторной отправки");await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();await expect(tp.getByRole("button",{name:"Повторить отправку",exact:true})).toBeVisible();await tp.unroute(pattern);await tp.locator(`.dialog-row[title="${users[2].display_name}"]`).click();await tp.locator(`.dialog-row[title="${users[1].display_name}"]`).click();await expect(tp.getByRole("button",{name:"Повторить отправку",exact:true})).toBeVisible();await tp.getByRole("button",{name:"Повторить отправку",exact:true}).click();await expect(tp.locator(".bubble p").filter({hasText:"Проверка повторной отправки"})).toHaveCount(1);assert.equal((await call(teacher,"GET",path)).messages.filter(m=>m.body==="Проверка повторной отправки").length,1);
 await input.fill("Черновик первого диалога");await call(other,"POST",`/api/v1/messages/conversations/${b.id}`,{body:"Сообщение второго ученика"},201);const second=tp.locator(`.dialog-row[title="${users[2].display_name}"]`);await expect(second.locator("em")).toHaveText("1");await second.click();const active=tp.locator(".conversation-thread:not([hidden])");await expect(active.locator(".chat-head")).toContainText(users[2].display_name);await expect(input).toHaveValue("");await expect(active.locator(".message-feed")).toContainText("Сообщение второго ученика");await input.fill("Черновик второго диалога");await tp.locator(`.dialog-row[title="${users[1].display_name}"]`).click();await expect(input).toHaveValue("Черновик первого диалога");
 await expect(tp).toHaveURL(baseURL+`/messages?conversation=${a.id}`);
 await tp.getByRole("button",{name:"Открыть уведомления",exact:true}).click();
 await tp.getByRole("region",{name:"Уведомления",exact:true}).locator(`a[href="/messages?conversation=${b.id}"]`).last().click();
 await expect(tp).toHaveURL(baseURL+`/messages?conversation=${b.id}`);await expect(active.locator(".chat-head")).toContainText(users[2].display_name);await expect(input).toHaveValue("Черновик второго диалога");
 await tp.goBack();await expect(tp).toHaveURL(baseURL+`/messages?conversation=${a.id}`);await expect(active.locator(".chat-head")).toContainText(users[1].display_name);await expect(input).toHaveValue("Черновик первого диалога");
 await tp.goForward();await expect(tp).toHaveURL(baseURL+`/messages?conversation=${b.id}`);await expect(active.locator(".chat-head")).toContainText(users[2].display_name);await expect(input).toHaveValue("Черновик второго диалога");
 const routedBody=`Ответ после уведомления ${token}`,sentRequest=tp.waitForRequest(req=>req.method()==="POST"&&/\/api\/v1\/messages\/conversations\/[^/]+$/.test(new URL(req.url()).pathname));
 await input.fill(routedBody);await tp.getByRole("button",{name:"Отправить сообщение",exact:true}).click();const routedRequest=await sentRequest;assert.equal(new URL(routedRequest.url()).pathname,`/api/v1/messages/conversations/${b.id}`);assert.equal(routedRequest.postDataJSON().body,routedBody);
 await expect(active.locator(".bubble p").filter({hasText:routedBody})).toHaveCount(1);await expect.poll(async()=> (await call(teacher,"GET",`/api/v1/messages/conversations/${b.id}`)).messages.filter(m=>m.body===routedBody).length).toBe(1);assert.equal((await call(teacher,"GET",path)).messages.some(m=>m.body===routedBody),false);
 await input.fill("Сохранённый черновик второго диалога");
 async function unavailable(page,id){
  const sends=[],reads=[],record=req=>{const requestPath=new URL(req.url()).pathname;if(req.method()==="POST"&&/\/api\/v1\/messages\/conversations\/[^/]+$/.test(requestPath))sends.push(requestPath);if(requestPath===`/api/v1/messages/conversations/${id}`)reads.push(requestPath);};page.on("request",record);
  try{
   await page.evaluate(id=>history.pushState(null,"",`/messages?conversation=${id}`),id);await expect(page).toHaveURL(baseURL+`/messages?conversation=${id}`);await expect(page.locator(".chat-panel")).toContainText("Диалог недоступен.");await expect(page.locator(".conversation-thread:not([hidden])")).toHaveCount(0);await expect(page.locator(".dialog-row.active")).toHaveCount(0);await expect(page.getByRole("textbox",{name:"Сообщение",exact:true})).toHaveCount(0);await expect(page.getByRole("button",{name:"Отправить сообщение",exact:true})).toHaveCount(0);
   await page.locator(".composer").evaluateAll(forms=>forms.forEach(form=>form.requestSubmit()));assert.deepEqual(sends,[]);assert.deepEqual(reads,[]);
  }finally{page.off("request",record);}
 }
 await unavailable(tp,crypto.randomUUID());await tp.goBack();await expect(tp).toHaveURL(baseURL+`/messages?conversation=${b.id}`);await expect(active.locator(".chat-head")).toContainText(users[2].display_name);await expect(input).toHaveValue("Сохранённый черновик второго диалога");
 const studentInput=sp.getByRole("textbox",{name:"Сообщение",exact:true});await studentInput.fill("Личный черновик ученика");await unavailable(sp,b.id);await sp.goBack();await expect(sp).toHaveURL(baseURL+`/messages?conversation=${a.id}`);await expect(studentInput).toHaveValue("Личный черновик ученика");
 await sp.bringToFront();await sp.getByRole("textbox",{name:"Сообщение",exact:true}).focus();await expect.poll(async()=> (await call(student,"GET","/api/v1/messages/conversations")).conversations[0].unread_count).toBe(0);
 await sp.getByRole("button",{name:"Открыть уведомления",exact:true}).tap();await expect(sp.getByRole("region",{name:"Уведомления",exact:true})).toContainText("Новое сообщение");await sp.getByRole("button",{name:"Открыть уведомления",exact:true}).tap();
 for (const width of [320, 350, 390, 425, 760, 761, 820, 1024, 1160, 1161, 1366, 1440]) {
  await sp.setViewportSize({width,height:width===1366?936:900});
  const shell=sp.locator(".messages-layout"), header=sp.locator(".app-header"), chat=sp.locator(".conversation-thread:not([hidden]) .chat-head");
  await expect(header).toHaveCount(1);
  await expect(shell).toBeVisible();
  await expect(chat).toBeVisible();
  await expect.poll(()=>sp.evaluate(()=>document.documentElement.scrollWidth>innerWidth)).toBe(false);
  assert.equal(await sp.evaluate(()=>scrollY),0);
  const top=await header.boundingBox(), thread=await chat.boundingBox();
  assert.ok(top.y+top.height<=thread.y,`header overlap ${width}`);
  if (width <= 760) {
   await expect(sp.locator(".dialog-list")).toBeHidden();
  } else {
   await expect(sp.getByRole("heading",{name:"Сообщения",exact:true})).toBeVisible();
  }
  if (width === 390 || width === 1440) await sp.screenshot({path:dir+`student-${width}.png`,fullPage:true});
 }
 await tp.screenshot({path:dir+"teacher-1440.png",fullPage:true});
 await sp.setViewportSize({width:390,height:844});
 await sp.getByRole("button",{name:`Информация о чате: ${users[0].display_name}`}).click();
 await expect(sp.getByRole("dialog",{name:"Информация о чате"})).toBeVisible();
 await expect(sp.getByRole("dialog").getByRole("heading",{name:"Ближайшее занятие"})).toBeVisible();
 await sp.screenshot({path:dir+"student-context-390.png",fullPage:true});
 await sp.keyboard.press("Escape");
 await expect(sp.getByRole("dialog",{name:"Информация о чате"})).toHaveCount(0);
 await sp.getByRole("button",{name:"К диалогам"}).click();
 await expect(sp.getByRole("heading",{name:"Сообщения",exact:true})).toBeVisible();
 await sp.screenshot({path:dir+"student-list-390.png",fullPage:true});
 const searchMessage = "Здравствуйте! Повторим дроби.";
 await tp.goto(`${baseURL}/messages?conversation=${a.id}`);
 await tp.getByRole("button",{name:"Поиск в переписке",exact:true}).click();
 await tp.getByRole("textbox",{name:"Текст сообщения"}).fill("повторим дроби");
 await tp.getByRole("button",{name:"Найти сообщение",exact:true}).click();
 await tp.getByRole("list",{name:"Результаты поиска"}).getByRole("button",{name:searchMessage}).click();
 const match = tp.locator(".chat-line.highlighted");
 await expect(match).toContainText(searchMessage);
 await match.getByLabel("Действия с сообщением").focus();
 await tp.keyboard.press("Enter");
 await match.getByRole("button",{name:"Ответить",exact:true}).click();
 await expect(tp.locator(".chat-reply-draft")).toContainText(searchMessage);
 await input.fill("Ответ на найденное сообщение");
 await input.press("Enter");
 await expect(tp.locator(".bubble").filter({hasText:"Ответ на найденное сообщение"}).locator(".chat-quote")).toContainText(searchMessage);
 await tp.getByLabel("Действия с чатом").focus();
 await tp.keyboard.press("Enter");
 await tp.getByRole("button",{name:"Отключить уведомления",exact:true}).click();
 await expect(tp.getByRole("button",{name:"Включить уведомления",exact:true})).toBeVisible();

 const guardian = await request.newContext({baseURL});
 t.after(() => guardian.dispose());
 const parent = (await registerFixture(guardian,baseURL,{email:`guardian-${token}@example.test`,display_name:"Родитель тестовой семьи",
   role:"student",password:"MessagesBrowser123!",accept_terms:true})).user;
 const contactsPath = "/api/v1/messages/guardian-contacts";
 const db = new URL(process.env.REPET_E2E_TEST_DATABASE_URL);
 assert.equal(db.hostname, "127.0.0.1");
 assert.equal(db.pathname, "/repet_integration_preview");
 const familyLinks = [];
 for (const [index, api] of [student,other].entries()) {
   const invitation = await call(teacher,"POST",`/api/v1/family/students/${users[index+1].id}/requests`,{guardian_email:parent.email},201);
   await call(api,"POST",`/api/v1/family/links/${invitation.link.id}/confirm`,{confirm_share:true});
   const inviteToken = new URL(invitation.accept_url,baseURL).hash.slice("#token=".length);
   await call(guardian,"POST","/api/v1/family/invitations/accept",{token:inviteToken});
   assert.match(invitation.link.id,/^[a-f0-9-]{36}$/u);
   familyLinks.push(invitation.link.id);
 }
 assert.deepEqual((await call(guardian,"GET",contactsPath)).contacts,[]);
 for (const link of familyLinks) {
   execFileSync("psql",[db.href,"-X","-v","ON_ERROR_STOP=1","-c",
     `insert into guardian_chat_grants(relation_id,guardian_link_id,guardian_id)
      select requested_by_relation_id,id,guardian_id from guardian_links where id='${link}'`],{stdio:"pipe"});
 }

 const guardianPage = await (await browser.newContext({storageState:await guardian.storageState(),viewport:{width:1366,height:936}})).newPage();
 await guardianPage.goto(baseURL+"/messages");
 await guardianPage.getByRole("button",{name:"Новый диалог"}).click();
 const contacts = guardianPage.getByRole("dialog",{name:"Новый диалог"});
 await contacts.getByRole("button",{name:new RegExp(users[1].display_name)}).click();
 await expect(guardianPage.locator(".chat-head")).toContainText(users[1].display_name);
 await guardianPage.getByRole("textbox",{name:"Сообщение",exact:true}).fill("Подтверждаю время занятия");
 await guardianPage.getByRole("button",{name:"Отправить сообщение",exact:true}).click();
 await expect(guardianPage.locator(".bubble p")).toContainText("Подтверждаю время занятия");
 await expect(guardianPage.locator(".student-context")).toContainText("Опубликованные отчёты");
 for (const width of [761, 1161, 1366]) {
  await guardianPage.setViewportSize({width, height:936});
  const heading = guardianPage.locator(".dialog-list-heading h1");
  await expect(heading).toBeVisible();
  await expect.poll(() => heading.evaluate(el => {
   const range = document.createRange();
   range.selectNodeContents(el);
   return range.getClientRects().length;
  })).toBe(1);
  await expect(guardianPage.getByRole("button",{name:"Отправить чек",exact:true})).toBeVisible();
 }
 await guardianPage.screenshot({path:dir+"guardian-1366.png",fullPage:true});
 const familyPath = new URL(guardianPage.url()).searchParams.get("conversation");
 await call(guardian,"GET",path,undefined,404);
 await call(student,"GET",`/api/v1/messages/conversations/${familyPath}`,undefined,404);
 await call(student,"POST",`/api/v1/family/links/${familyLinks[0]}/revoke`,{});
 await expect(guardianPage.locator(".chat-panel")).toContainText("Диалог недоступен.");
 await expect(guardianPage.getByText("Подтверждаю время занятия", {exact:true})).toHaveCount(0);
 await call(student,"GET",path);
 await guardianPage.getByRole("button",{name:"Новый диалог"}).click();
 await guardianPage.getByRole("dialog",{name:"Новый диалог"}).getByRole("button",{name:new RegExp(users[2].display_name)}).click();
 await expect(guardianPage.locator(".chat-head")).toContainText(users[2].display_name);

});
