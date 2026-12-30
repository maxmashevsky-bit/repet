const {ivan: syncedStudent, firstTask: syncedFirstTask, due: syncDue, time: syncTime, fileLinks: syncFileLinks, uploadFiles: syncUploads, send: sendSync} = RepetDemo;
const teacherEventIds = new Set();
const subjectNames = {physics:'Физика', math:'Профильная математика'};
const familyChild = id => id === 'sasha' ? 'alex' : id;
const teacherChild = id => id === 'alex' ? 'sasha' : id;

function ensureStudentThread(teacherId) {
 const id = 'ivan-' + teacherId;
 let chat = chats.find(row => row.id === id);
 if (!chat) {
  chat = {id, studentId:syncedStudent.id, thread:'student', teacherId, parent:syncedStudent.name, initial:'ИО', unread:0, last:'Начать переписку', time:'', messages:[]};
  chats.push(chat);
 }
 return chat;
}

function addDemoMessage(chat, event, text, attachments = []) {
 if (!chat) return;
 chat.messages.push({id:event.id, from:event.source, text, time:syncTime(event.at), attachments});
 chat.last = text || attachments[0]?.name || 'Вложение';
 chat.time = syncTime(event.at);
 if (event.source !== 'teacher' && !(activeChat === chat.id && activePage === 'messages' && !document.hidden)) chat.unread++;
}

function teacherNotice(event, title, detail, page) {
 notifications.unshift({title, detail, time:syncTime(event.at), read:false, page});
}

function applyTeacherEvent(event) {
 const d = event.data;
 if (event.type === 'application.created') {
  if (applicationById(d.applicationId)) return false;
  studentApplications.unshift({
   id:d.applicationId, status:'new', shared:true, studentName:d.studentName, grade:d.grade, subject:d.subject,
   parent:d.parent, parentEmail:d.parentEmail, goal:d.goal || 'Уточнить на первом занятии',
   parentMessage:d.goal || 'Комментарий не указан',
   level:'Уточняется', frequency:'По согласованию', schedule:'По согласованию', format:'По согласованию',
   receivedAt:syncTime(event.at),
  });
  teacherNotice(event, 'Новая заявка на обучение', d.studentName + ' · ' + d.subject, 'home');
  return true;
 }
 if (event.type === 'application.decided') {
  return settleApplication(d.applicationId, d.status === 'accepted' ? 'accept' : 'decline');
 }
 const id = teacherChild(d.childId);
 const s = student(id);
 if (!s) return false;
 const a = assignments.find(row => row.id === d.assignmentId && row.studentId === id);
 switch (event.type) {
  case 'payment.submitted': {
   if (payments.some(row => row.id === d.paymentId)) return false;
   const dateISO = event.at.slice(0, 10);
   payments.unshift({
    id:d.paymentId, studentId:id, package:d.lessons, amount:d.amount, file:d.file,
    receipt:d.file.name, date:dateRu(dateISO) + ', ' + syncTime(event.at), dateISO, status:'pending',
   });
   teacherNotice(event, 'Чек на проверке', s.name + ' · ' + money(d.amount), 'finance');
   return true;
  }
  case 'payment.decided': {
   const payment = payments.find(row => row.id === d.paymentId && row.studentId === id);
   return settlePayment(payment, d.status, d.reason);
  }
  case 'assignment.created': {
   if (a) return false;
   const {assignmentId, childId, ...fields} = d;
   assignments.unshift({...fields, id:assignmentId, studentId:id, due:dateRu(d.dueISO), status:'assigned', submitted:'Не отправлено', attempts:0, createdAt:event.at, updatedAt:event.at, history:[{at:syncTime(event.at), label:'Задание отправлено ученику', detail:'Срок: ' + syncDue(d)}]});
   return true;
  }
  case 'assignment.submitted':
   if (!a) return false;
   Object.assign(a,{status:'review',studentResponse:d.answer||'',studentFiles:d.files||[],submitted:syncTime(event.at), attempts:(a.attempts||0)+1});
   assignmentHistory(a, 'Ученик отправил работу', d.files?.length ? 'С вложениями' : '');
   teacherNotice(event, 'Работа на проверке', s.name + ' · ' + a.title, 'assignments');
   return true;
  case 'assignment.reviewed':
   if (!a) return false;
   Object.assign(a,{status:d.status,comment:d.comment,score:d.score,maxScore:d.maxScore,checkedAt:d.status==='checked'?event.at:undefined});
   assignmentHistory(a,d.status==='checked'?'Проверено и закрыто':'Возвращено на доработку',d.comment);
   return true;
  case 'lesson.updated':
   for (const row of d.lessons) {
    const previous = lessons.find(lesson => lesson.id === row.id);
    if (previous) Object.assign(previous,row);
    else lessons.push({...row, studentId:id, rateSnapshot:s.rate});
   }
   return true;
  case 'chat.message': {
   const chat = d.thread === 'student' ? ensureStudentThread(d.teacherId) : ensureChatForStudent(id);
   addDemoMessage(chat, event, d.text, d.files);
   if (event.source !== 'teacher') teacherNotice(event, 'Новое сообщение · ' + chat.parent, chat.last, 'messages');
   return true;
  }
  case 'schedule.requested': {
   const lessonId = ({'alex-lesson-0':'l4','alex-lesson-1':'l8','maria-lesson-0':'l5'})[d.lessonId] || d.lessonId;
   const lesson = lessons.find(row => row.id === lessonId && row.studentId === id);
   const absence = d.kind === 'absence';
   if ((!lesson && d.kind === 'reschedule') || rescheduleRequests.some(row => row.id === d.requestId)) return false;
   const actor = event.source === 'student' ? s.name : s.parent;
   if (d.kind === 'reschedule') {
    rescheduleRequests.unshift({id:d.requestId, studentId:id, lessonId, parent:actor, source:event.source,
     original:dateRu(lesson.date) + ', ' + lesson.time, preferredDate:d.preferredDate, preferredTime:d.preferredTime || 'Любое время', reason:d.reason || '', status:'new'});
   }
   const title = absence ? 'Уведомление об отсутствии' : 'Запрос по расписанию';
   const text = [title, lesson?.title, d.reason || d.text].filter(Boolean).join(' · ');
   addDemoMessage(event.source === 'student' ? ensureStudentThread('physics') : ensureChatForStudent(id), event, text);
   teacherNotice(event, title, actor + (lesson ? ' · ' + dateRu(lesson.date) + ', ' + lesson.time : ''), 'calendar');
   return true;
  }
  case 'schedule.decided':
  case 'schedule.confirmed': {
   const request = rescheduleRequests.find(row => row.id === d.requestId);
   if (!request) return false;
   Object.assign(request, {status:d.status === 'proposed' ? 'offered' : d.status, proposedDate:d.date, proposedTime:d.time});
   const lesson = lessons.find(row => row.id === request.lessonId && row.studentId === id);
   if (d.status === 'confirmed' && lesson && d.date && d.time) Object.assign(lesson,{date:d.date,time:d.time});
   if (event.source !== 'teacher') teacherNotice(event, d.status === 'confirmed' ? 'Перенос подтверждён' : 'Новое время отклонено', s.name, 'calendar');
   return true;
  }
  default:
   return false;
 }
}

function receiveTeacherEvents(events) {
 let changed = false;
 for (const event of events) {
  const isApplicationOrPayment = /^(application|payment)\./.test(event.type);
  // Older saves recorded these events before the teacher cabinet handled them.
  if (!isApplicationOrPayment && teacherEventIds.has(event.id)) continue;
  teacherEventIds.add(event.id);
  changed = applyTeacherEvent(event) || changed;
 }
 if (changed) renderAll();
}

async function publishTeacher(type, data) {
 const event = await RepetBridge.publish(type,data);
 receiveTeacherEvents([event]);
}

function publishApplicationDecision(control, application, decision) {
 const accepted = decision === 'accept';
 sendSync(control, async () => {
  await publishTeacher('application.decided', {
   applicationId:application.id, parentEmail:application.parentEmail,
   status:accepted ? 'accepted' : 'declined',
   ...(accepted ? {childId:'student-' + application.id} : {}),
  });
  if ($('#modalBackdrop').contains(control)) closeModal();
  toast(accepted ? 'Профиль ученика создан' : 'Заявка отклонена');
 });
}

function publishPaymentDecision(control, payment, status, reason = '') {
 sendSync(control, async () => {
  await publishTeacher('payment.decided', {
   childId:familyChild(payment.studentId), paymentId:payment.id, status, reason,
  });
  if ($('#modalBackdrop').contains(control)) closeModal();
  toast(status === 'confirmed' ? 'Оплата подтверждена' : 'Чек отклонён');
 });
}

function publishAssignment(event, data, s) {
 const form = event.target;
 const files = [...form.elements.files.files];
 const assignmentId = form.dataset.assignmentId ||= crypto.randomUUID();
 sendSync(event.submitter, async () => {
  await publishTeacher('assignment.created',{...data, childId:s.id, assignmentId, subject:s.subject.split(' · ')[0], files:await syncUploads(files)});
  selectedAnalyticsStudent = learningStudentId = s.id;
  if ($('#modalBody').contains(form)) closeModal();
  setTrainingTab(data.type === 'exam' ? 'exams' : 'tasks');
  toast('Задание появилось в кабинетах ученика и родителя');
 });
}

function publishReview(button, assignment, review) {
 sendSync(button, async () => {
  await publishTeacher('assignment.reviewed',{childId:assignment.studentId, assignmentId:assignment.id, ...review});
  if ($('#modalFoot').contains(button)) closeModal();
  setTrainingTab(review.status === 'checked' ? 'checked' : 'revision');
  toast(review.status === 'checked' ? 'Результат опубликован' : 'Работа возвращена на доработку');
 });
}

function publishScheduleProposal(button, request, date, time) {
 const text = 'Предлагаю перенести занятие на ' + dateRu(date) + ' в ' + time + '.';
 sendSync(button, async () => {
  await publishTeacher('schedule.decided',{childId:familyChild(request.studentId), kind:'reschedule', requestId:request.id, lessonId:request.lessonId, status:'proposed', date, time, text});
  if ($('#modalFoot').contains(button)) closeModal();
  toast('Предложение отправлено. Ожидается подтверждение.');
 });
}

function publishLessons(event, items, after) {
 const fields = items.map(({id,date,time,title,status,duration,format,note}) => ({id,date,time,title,status,duration,format,note}));
 sendSync(event.submitter, async () => {
  await publishTeacher('lesson.updated',{childId:syncedStudent.id,lessons:fields});
  if ($('#modalBody').contains(event.target)) closeModal();
  after?.();
  renderAll();
  toast('Расписание обновлено в трёх кабинетах');
 });
}

function startTeacherSync() {
 const profile = student(syncedStudent.id);
 if (profile?.name === 'Иван' && profile.grade === '10 класс') Object.assign(profile, {name:syncedStudent.name,grade:syncedStudent.grade});
 if (!assignments.some(row => row.id === syncedFirstTask.id)) {
  assignments.unshift({...syncedFirstTask, studentId:syncedStudent.id, due:dateRu(syncedFirstTask.dueISO), status:'assigned', submitted:'Не отправлено', attempts:0});
 }
 if (!$('#chatForm').dataset.syncBound) {
  $('#chatForm').dataset.syncBound = 'true';
  $('#chatForm').addEventListener('submit', event => {
   event.preventDefault();
   const chat = chats.find(row => row.id === activeChat);
   if (!chat?.studentId) return;
   const input = $('#chatInput'), files = attachedFiles, text = input.value.trim();
   if (!text && !files.length) return;
   sendSync(event.submitter, async () => {
    await publishTeacher('chat.message',{childId:familyChild(chat.studentId),thread:chat.thread || 'parent', ...(chat.teacherId ? {teacherId:chat.teacherId} : {}),text,files:await syncUploads(files)});
    if (input.value.trim() === text) input.value = '';
    if (files === attachedFiles) {
     attachedFiles = [];
     $('#chatFile').value = '';
     $('#chatFileQueue').textContent = '';
    }
   });
  });
 }
 ensureStudentThread('physics');
 ensureStudentThread('math');
 renderAll();
 RepetBridge.connect('teacher',receiveTeacherEvents);
}
