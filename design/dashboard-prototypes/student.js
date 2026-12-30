const $ = selector => document.querySelector(selector);
const $$ = selector => [...document.querySelectorAll(selector)];
const {ivan, firstTask, lessons: seedLessons, time, date, due, fileLinks, uploadFiles, send} = RepetDemo;
const demoToday = '2026-12-01';
const storageKey = 'repet-student-cabinet-v1';
let preferences;
try { preferences = JSON.parse(localStorage.getItem(storageKey) || '{}') || {}; } catch { preferences = {}; }
const savePreferences = () => {
  try { localStorage.setItem(storageKey, JSON.stringify(preferences)); }
  catch { toast('Не удалось сохранить настройки в этом браузере'); }
};
const escape = value => String(value ?? '').replace(/[&<>"']/g, char => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'})[char]);
const icon = name => `<svg class="icon" aria-hidden="true"><use href="#i-${name}"/></svg>`;
const empty = message => `<p class="empty-state">${message}</p>`;
const score = task => `${task.score} / ${task.maxScore}`;
const teacher = ivan.teacher;
const tasks = new Map([
  [firstTask.id, {...firstTask, status:'assigned'}],
  ['a3', {id:'a3', type:'exam', subject:'Физика', title:'Пробный ЕГЭ · механика', dueISO:'2026-11-28', dueTime:'20:00', status:'checked', score:72, maxScore:100, comment:'Хорошая работа. Повторить задачи на законы Ньютона.'}],
]);
const lessons = new Map(seedLessons.map(lesson => [lesson.id, {...lesson}]));
const requests = new Map();
const dialogs = {
  physics: {label:'Физика', messages:[{from:'teacher', text:'Иван, на следующем занятии разберём электрические цепи. Если возникнет вопрос по домашней работе, пиши сюда.', time:'30 ноября'}]},
  math: {label:'Профильная математика', messages:[]},
};
const materials = [
  {id:'ohm', subject:'Физика', title:'Электродинамика: формулы и алгоритмы', text:'Закон Ома для участка цепи: I = U / R. При последовательном соединении ток одинаковый, а сопротивления складываются. При параллельном соединении напряжение одинаковое, а общее сопротивление находят из суммы обратных сопротивлений. Для смешанной цепи сначала упрости одну группу, затем перерисуй схему.'},
  {id:'circuits', subject:'Физика', title:'Практика: смешанные электрические цепи', text:'Два резистора по 6 Ом соединены параллельно, а резистор 3 Ом подключён к ним последовательно. Найди общее сопротивление и силу тока при напряжении 12 В. Сначала нарисуй схему, затем проверь единицы измерения.'},
  {id:'parameters', subject:'Профильная математика', title:'Параметры: метод интервалов', text:'Отметь значения параметра, при которых меняются число решений или порядок корней. Проверь один пример внутри каждого интервала. Граничные случаи проверь подстановкой отдельно.'},
  {id:'algorithms', subject:'Информатика', title:'Тренажёр: сложность алгоритма', text:'Сравни линейный и двоичный поиск. Посчитай максимальное количество сравнений для 16 элементов и объясни, почему перед двоичным поиском массив должен быть упорядочен.'},
  {id:'essay', subject:'Русский язык', title:'Памятка к сочинению ЕГЭ', text:'Выдели проблему, найди два примера из текста и прокомментируй каждый. Определи связь между примерами и объясни, как она помогает понять позицию автора.'},
];
const activeTask = task => ['assigned', 'revision'].includes(task.status);
const statusLabels = {assigned:'К сдаче', revision:'На доработке', submitted:'На проверке', checked:'Проверено'};
const upcoming = () => [...lessons.values()].filter(lesson => lesson.date >= demoToday && lesson.status === 'scheduled').sort((a,b) => (a.date+a.time).localeCompare(b.date+b.time));
const taskOrder = (a,b) => (a.dueISO+a.dueTime).localeCompare(b.dueISO+b.dueTime);
const checkedTasks = () => [...tasks.values()].filter(task => task.status === 'checked').sort((a,b) => String(b.reviewedAt || b.dueISO).localeCompare(String(a.reviewedAt || a.dueISO)));
const seen = new Set();
const readNotices = new Set(preferences.readNotices || []);
const notifications = [];
let page = '';
let kind = 'homework';
let activeDialog = 'physics';
let calendarDate = demoToday;
let selectedDate = demoToday;
let calendarView = 'month';
let toastTimer;

function toast(message) {
  $('#toast').textContent = message;
  $('#toast').classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('#toast').classList.remove('show'), 3200);
}

function showModal(title, subtitle, body, footer = '') {
  $('#modalTitle').textContent = title;
  $('#modalSubtitle').textContent = subtitle;
  $('#modalBody').innerHTML = body;
  $('#modalFoot').innerHTML = footer;
  $('#modalBackdrop').classList.add('show');
}

function closeModal() {
  $('#modalBackdrop').classList.remove('show');
}

function setPage(next, {replace = false, focus = false} = {}) {
  const section = document.getElementById('page-' + next);
  if (!section) return;
  const changed = next !== page;
  page = next;
  $$('.tab-page, [data-page][data-go]').forEach(element => element.classList.toggle('active', element.dataset.page === page));
  $('#nav').classList.remove('open');
  const address = next === 'home' ? location.pathname + location.search : '#' + page;
  if (address.startsWith('#') ? address !== location.hash : location.hash) {
    history[replace ? 'replaceState' : 'pushState']({}, '', address);
  }
  renderPage();
  if (changed) {
    window.scrollTo({top:0, behavior:'instant'});
    if (focus) {
      const heading = section.querySelector('h1');
      heading.tabIndex = -1;
      heading.focus({preventScroll:true});
    }
  }
}

function restorePage() {
  const target = location.hash.slice(1);
  if (target === 'main') return;
  if (target === 'materials') {
    kind = 'materials';
    setPage('learning', {replace:true});
    return;
  }
  setPage(document.getElementById('page-' + target) ? target : 'home', {replace:true});
}

function nextLessonCard(lesson) {
  const kicker = '<p class="lesson-kicker">Ближайшее занятие</p>';
  if (!lesson) return kicker + '<h2>Занятий пока нет</h2><div class="cabinet-actions"><button class="btn btn-white" data-go="calendar">Открыть календарь</button></div>';
  return `${kicker}
    <h2>${escape(lesson.title)}</h2>
    <p class="lesson-meta">
      <span>${icon('calendar')} ${escape(date(lesson.date))} · ${escape(lesson.time)} · ${lesson.duration} мин</span>
      <span>${icon('clock')} МСК</span>
    </p>
    <p class="lesson-topic">${[lesson.note, teacher].filter(Boolean).map(escape).join(' · ')}</p>
    <div class="cabinet-actions">
      <button class="btn btn-white" data-lesson="${escape(lesson.id)}">Открыть занятие</button>
      <button class="btn btn-outline" data-go="messages">Написать преподавателю</button>
    </div>`;
}

function taskRow(task, action = 'Открыть') {
  return `<div class="student-row"><span class="stat-icon ${task.status === 'revision' ? 'orange' : ''}">${icon(task.type === 'exam' ? 'target' : 'clipboard')}</span><div class="row-copy"><strong>${escape(task.title)}</strong><small>${escape(task.subject)} · ${task.status === 'checked' ? escape(score(task)) : escape(due(task))}</small></div><button class="btn btn-ghost" data-task="${escape(task.id)}">${action}</button></div>`;
}

function renderHome() {
  const plannedLessons = upcoming();
  const queue = [...tasks.values()].filter(activeTask).sort(taskOrder);
  const checked = checkedTasks();
  const exam = checked.find(task => task.type === 'exam');
  const review = [...tasks.values()].filter(task => task.status === 'submitted').length;
  const stats = [
    ['К сдаче', queue.length, queue[0] ? 'Ближайший срок · ' + due(queue[0]) : 'Все работы отправлены', 'clipboard', 'learning', 'orange'],
    ['На проверке', review, 'Отправленные работы', 'clock', 'learning', ''],
    ['Занятия на неделе', plannedLessons.filter(lesson => lesson.date <= '2026-12-07').length, '1–7 декабря', 'calendar', 'calendar', ''],
    ['Последний пробник', exam ? score(exam) : '—', exam?.subject || 'Результаты появятся после проверки', 'chart', 'progress', ''],
  ];
  $('#heroFocus').textContent = ivan.grade + ' · ' + (preferences.focus || 'Подготовка к ЕГЭ');
  $('#studentTodayDate').textContent = date(demoToday);
  const agenda = [
    ...plannedLessons.filter(lesson => lesson.date === demoToday).map(lesson => ({
      time: lesson.time, title: lesson.title, detail: lesson.note || teacher, action: 'lesson', id: lesson.id,
    })),
    ...queue.filter(task => task.dueISO === demoToday).map(task => ({
      time: task.dueTime, title: task.title, detail: 'Срок сдачи', action: 'task', id: task.id,
    })),
  ].sort((a,b) => a.time.localeCompare(b.time));
  $('#studentToday').innerHTML = agenda.map(({time,title,detail,action,id}) => `
    <button class="student-agenda-row" data-${action}="${escape(id)}">
      <time>${escape(time)}</time><span><strong>${escape(title)}</strong><small>${escape(detail)}</small></span>
    </button>`).join('') || empty('На сегодня занятий и сроков сдачи нет.');
  $('#nextLesson').innerHTML = nextLessonCard(plannedLessons[0]);
  $('#homeStats').innerHTML = stats.map(([label,value,detail,glyph,target,accent],index) => `<button class="stat stat-link" data-go="${target}" ${index === 1 ? 'data-review-queue' : ''}><span class="stat-top"><span class="stat-label">${label}</span><span class="stat-icon ${accent}">${icon(glyph)}</span></span><strong class="stat-value">${escape(value)}</strong><span class="stat-foot">${escape(detail)}</span></button>`).join('');
  $('#homeAssignments').innerHTML = queue.slice(0,4).map(task => taskRow(task, task.status === 'revision' ? 'Доработать' : 'Выполнить')).join('') || empty('Открытых заданий пока нет.');
  const feedback = checked[0];
  $('#homeFeedback').innerHTML = feedback ? `<blockquote class="feedback-quote">${escape(feedback.comment)}</blockquote><div class="feedback-footer"><small>${escape(teacher)} · ${escape(feedback.subject)}</small><button class="btn btn-ghost" data-task="${escape(feedback.id)}">Смотреть работу</button></div>` : empty('Здесь будет комментарий к последней проверенной работе.');
}

function renderLearning() {
  const forMaterials = kind === 'materials';
  const items = forMaterials ? materials : [...tasks.values()].filter(task => {
    if (kind === 'checked' || kind === 'submitted') return task.status === kind;
    return task.type === kind;
  }).sort(taskOrder);
  const subject = $('#subjectFilter').value;
  const subjects = [...new Set(items.map(item => item.subject))].sort(new Intl.Collator('ru').compare);
  $('#subjectFilter').innerHTML = '<option value="">Все предметы</option>' + subjects.map(name => `<option value="${escape(name)}">${escape(name)}</option>`).join('');
  $('#subjectFilter').value = subjects.includes(subject) ? subject : '';
  $('#favoritesFilter').hidden = !forMaterials;
  $$('[data-kind]').forEach(button => {
    button.classList.toggle('active', button.dataset.kind === kind);
    button.setAttribute('aria-pressed', String(button.dataset.kind === kind));
  });
  const query = $('#learningSearch').value.trim().toLocaleLowerCase('ru-RU');
  const chosen = $('#subjectFilter').value;
  const filtered = items.filter(item =>
    (!chosen || item.subject === chosen) &&
    (!query || item.title.toLocaleLowerCase('ru-RU').includes(query)) &&
    (!forMaterials || !$('#favoritesOnly').checked || preferences.favorites?.includes(item.id))
  );
  const queueLink = kind === 'submitted' ? '<div class="filter-row"><strong>Работы на проверке</strong><button class="btn btn-ghost" data-kind="homework">К списку заданий</button></div>' : '';
  $('#learningContent').innerHTML = queueLink + (filtered.map(item => {
    const favorite = Boolean(preferences.favorites?.includes(item.id));
    return `<article class="card item-card"><span class="stat-icon ${item.status === 'revision' ? 'orange' : ''}">${icon(forMaterials ? 'book-open' : item.type === 'exam' ? 'target' : 'clipboard')}</span><div><h2>${escape(item.title)}</h2><p>${escape(item.subject)}${forMaterials ? '' : ' · ' + escape(due(item))}</p>${item.details ? '<p>' + escape(item.details) + '</p>' : ''}</div>
    <div class="item-actions">${forMaterials ? `<button class="btn btn-ghost" data-favorite="${item.id}" aria-pressed="${favorite}">${favorite ? '★ В избранном' : '☆ В избранное'}</button><button class="btn btn-soft" data-material="${item.id}">Читать</button>` : `<span class="status ${item.status}">${statusLabels[item.status]}</span><button class="btn btn-soft" data-task="${escape(item.id)}">${activeTask(item) ? item.status === 'revision' ? 'Доработать' : 'Выполнить' : 'Открыть'}</button>`}</div></article>`;
  }).join('') || `<article class="card">${empty(forMaterials ? 'Подходящих материалов пока нет.' : 'В этом списке пока нет работ.')}</article>`);
}

function openTask(id) {
  const task = tasks.get(id);
  if (!task) return;
  const writable = activeTask(task);
  const response = task.answer || task.answerFiles?.length ? `<h3>Последняя отправка</h3><p>${escape(task.answer)}</p>${fileLinks(task.answerFiles, escape)}` : '';
  const form = writable ? `<form id="assignmentForm"><label for="answer">Твой ответ</label><textarea id="answer" class="field" name="answer" maxlength="10000" rows="4" placeholder="Напиши решение или прикрепи файл"></textarea><label for="answerFiles">Вложения</label><input type="file" class="field" id="answerFiles" multiple><small class="muted">До 5 файлов, каждый до 10 МБ</small></form>` : '';
  showModal(task.title, task.subject + ' · ' + due(task), `<span class="status ${task.status}">${statusLabels[task.status]}${task.status === 'checked' ? ' · ' + escape(score(task)) : ''}</span>${task.condition ? `<h3>Условие</h3><p>${escape(task.condition)}</p>` : ''}${fileLinks(task.files,escape)}${task.comment ? `<h3>Комментарий преподавателя</h3><blockquote class="feedback-quote">${escape(task.comment)}</blockquote>` : ''}${response}${form}`, `<button class="btn btn-ghost" data-close>Закрыть</button>${writable ? '<button class="btn btn-primary" type="submit" form="assignmentForm">Отправить преподавателю</button>' : ''}`);
  $('#assignmentForm')?.addEventListener('submit', event => {
    event.preventDefault();
    const answer = $('#answer').value.trim();
    const files = [...$('#answerFiles').files];
    if (!answer && !files.length) { toast('Добавь ответ или прикрепи файл'); return; }
    send(event.submitter, async () => {
      await publish('assignment.submitted', {assignmentId:id, answer, files:await uploadFiles(files)});
      if ($('#modalBody').contains(event.target)) closeModal();
      toast('Работа отправлена на проверку');
    });
  });
}

function shiftDate(key, days) {
  const value = new Date(key + 'T12:00:00Z');
  value.setUTCDate(value.getUTCDate() + days);
  return value.toISOString().slice(0,10);
}

const dayLabel = key => new Intl.DateTimeFormat('ru-RU',{weekday:'long',day:'numeric',month:'long',timeZone:'UTC'}).format(new Date(key + 'T12:00:00Z'));

function renderCalendar() {
  const firstOfMonth = calendarDate.slice(0,7) + '-01';
  const base = calendarView === 'week' ? calendarDate : firstOfMonth;
  const offset = (new Date(base + 'T12:00:00Z').getUTCDay() + 6) % 7;
  const days = calendarView === 'month' ? 42 : 7;
  const events = [
    ...[...lessons.values()].map(lesson => ({...lesson, kind:'lesson'})),
    ...[...tasks.values()].filter(activeTask).map(task => ({id:task.id, date:task.dueISO, time:task.dueTime, title:task.title, kind:'task'})),
  ];
  $('#calendarMonth').textContent = new Intl.DateTimeFormat('ru-RU',{month:'long',year:'numeric',timeZone:'UTC'}).format(new Date(calendarDate + 'T12:00:00Z'));
  $('#calendarGrid').innerHTML = ['Пн','Вт','Ср','Чт','Пт','Сб','Вс'].map(label => `<span class="weekday">${label}</span>`).join('') + Array.from({length:days}, (_,index) => {
    const day = shiftDate(base,index-offset);
    const items = events.filter(event => event.date === day);
    return `<button class="calendar-day ${day === demoToday ? 'today' : ''} ${day.slice(0,7) !== calendarDate.slice(0,7) ? 'other-month' : ''}" data-date="${day}" aria-label="${dayLabel(day)}${items.length ? ', событий: ' + items.length : ''}" aria-pressed="${day === selectedDate}"><strong>${Number(day.slice(-2))}</strong>${items.slice(0,2).map(item => `<span class="event-pill ${item.kind === 'task' ? 'deadline' : ''}">${escape(item.time)} · ${escape(item.title)}</span>`).join('')}</button>`;
  }).join('');
  $('#selectedDayTitle').textContent = dayLabel(selectedDate);
  $('#selectedDayEvents').innerHTML = events.filter(event => event.date === selectedDate).sort((a,b) => a.time.localeCompare(b.time)).map(event => `<div class="student-row"><div class="row-copy"><strong>${escape(event.note || event.title)}</strong><small>${escape(event.time)} · ${event.kind === 'task' ? 'Срок сдачи' : event.status === 'completed' ? 'Проведено' : event.status === 'scheduled' ? 'Занятие' : 'Статус обновлён'}</small></div><button class="btn btn-ghost" data-${event.kind}="${escape(event.id)}">Открыть</button></div>`).join('') || empty('На этот день ничего нет.');
  $('#absenceButton').disabled = !upcoming().length;
  $('#scheduleRequests').innerHTML = [...requests.values()].reverse().map(request => {
    const labels = {pending:'Ожидает ответа', proposed:'Предложено новое время', confirmed:'Перенос подтверждён', declined:'Предложение отклонено', sent:'Преподаватель уведомлён'};
    const buttons = request.status === 'proposed' && request.source === 'student' ? `<div class="filter-row"><button class="btn btn-primary" data-schedule-action="confirmed" data-request="${escape(request.id)}">Подтвердить</button><button class="btn btn-ghost" data-schedule-action="declined" data-request="${escape(request.id)}">Отклонить</button></div>` : '';
    return `<div class="request-row"><strong>${request.kind === 'absence' ? 'Предупреждение об отсутствии' : 'Перенос занятия'}</strong><p>${labels[request.status]}${request.date ? ' · ' + escape(date(request.date)) + ', ' + escape(request.time) : ''}</p>${buttons}</div>`;
  }).join('') || empty('Запросов по расписанию пока нет.');
  $$('[data-view]').forEach(button => {
    button.classList.toggle('active', button.dataset.view === calendarView);
    button.setAttribute('aria-pressed', String(button.dataset.view === calendarView));
  });
}

function navigateCalendar(direction) {
  if (calendarView === 'week') {
    calendarDate = selectedDate = shiftDate(calendarDate, direction * 7);
  } else {
    const reference = new Date(calendarDate.slice(0,7) + '-01T12:00:00Z');
    reference.setUTCMonth(reference.getUTCMonth()+direction);
    calendarDate = selectedDate = reference.toISOString().slice(0,10);
  }
  renderCalendar();
}

function openLesson(id) {
  const lesson = lessons.get(id);
  if (!lesson) return;
  const request = [...requests.values()].find(item => item.lessonId === id && ['pending','proposed'].includes(item.status));
  const available = lesson.status === 'scheduled' && lesson.date >= demoToday && !request;
  showModal(lesson.note || lesson.title, dayLabel(lesson.date) + ' · ' + lesson.time + ' МСК', `<p><strong>${escape(lesson.title)}</strong></p><p>${escape(teacher)} · ${escape(lesson.format)} · ${lesson.duration} мин</p>${request ? '<p>По этому занятию уже есть запрос. Статус доступен в календаре.</p>' : ''}`, `<button class="btn btn-ghost" data-close>Закрыть</button>${available ? `<button class="btn btn-primary" data-reschedule="${escape(id)}">Запросить перенос</button>` : ''}`);
}

function scheduleForm(kind, lesson) {
  const absence = kind === 'absence';
  const options = upcoming().map(item => `<option value="${escape(item.id)}">${escape(date(item.date))} · ${escape(item.time)} · ${escape(item.title)}</option>`).join('');
  showModal(absence ? 'Сообщить об отсутствии' : 'Запросить перенос', lesson ? dayLabel(lesson.date) + ' · ' + lesson.time : 'Преподаватель получит уведомление', `<form id="scheduleForm">${absence ? `<label for="scheduleLesson">Занятие</label><select id="scheduleLesson" name="lessonId" class="field" required>${options}</select>` : `<label for="preferredDate">Удобная дата</label><input id="preferredDate" class="field" name="preferredDate" type="date" min="${demoToday}" required><label for="preferredTime">Удобное время</label><select id="preferredTime" class="field" name="preferredTime"><option>Любое время</option><option>до 12:00</option><option>после 16:00</option><option>после 18:00</option></select>`}<label for="scheduleReason">Комментарий (необязательно)</label><textarea id="scheduleReason" name="reason" class="field" rows="3" maxlength="400"></textarea><small class="muted">${absence ? 'Занятие останется в календаре, пока преподаватель не обновит статус.' : 'Занятие останется в исходное время до подтверждения переноса.'}</small></form>`, '<button class="btn btn-ghost" data-close>Отмена</button><button class="btn btn-primary" type="submit" form="scheduleForm">Отправить</button>');
  const form = $('#scheduleForm');
  const requestId = crypto.randomUUID();
  form.addEventListener('submit', event => {
    event.preventDefault();
    const fields = new FormData(form);
    const item = lesson || lessons.get(fields.get('lessonId'));
    if (!item) return;
    send(event.submitter, async () => {
      const preferredDate = fields.get('preferredDate');
      const preferredTime = fields.get('preferredTime');
      const reason = fields.get('reason').trim();
      await publish('schedule.requested', {kind, requestId, lessonId:item.id, lessonTitle:item.title, originalDate:item.date, originalTime:item.time, preferredDate, preferredTime, reason});
      if ($('#modalBody').contains(form)) closeModal();
      setPage('calendar');
      toast(absence ? 'Преподаватель получил уведомление об отсутствии' : 'Запрос на перенос отправлен');
    });
  });
}

function renderMessages() {
  $('#conversationList').innerHTML = Object.entries(dialogs).map(([id,dialog]) => `<button class="conversation ${id === activeDialog ? 'active' : ''}" data-dialog="${id}" aria-pressed="${id === activeDialog}"><span class="avatar" aria-hidden="true">АП</span><span><strong>${dialog.label}</strong><small>${teacher}</small></span></button>`).join('');
  const dialog = dialogs[activeDialog];
  $('#chatHead').innerHTML = `<span class="avatar" aria-hidden="true">АП</span><div><strong>${teacher}</strong><small>${dialog.label}</small></div>`;
  const stream = $('#chatStream');
  const nearBottom = stream.scrollHeight - stream.clientHeight - stream.scrollTop < 64;
  const previousDialog = stream.dataset.dialog;
  const position = stream.scrollTop;
  stream.dataset.dialog = activeDialog;
  stream.innerHTML = dialog.messages.map(message => `<div class="bubble ${message.from === 'student' ? 'mine' : ''}">${escape(message.text || '')}${fileLinks(message.files, escape)}<time>${escape(message.time)}</time></div>`).join('') || empty('Напиши первое сообщение.');
  stream.scrollTop = nearBottom || previousDialog !== activeDialog ? stream.scrollHeight : position;
}

function compose(topic) {
  setPage('messages');
  const input = $('#chatInput');
  if (!input.value) input.value = 'Здравствуйте! ' + ({
    'Вопрос по заданию':'У меня вопрос по домашнему заданию.',
    'Вопрос по теме':'Подскажите, пожалуйста, как лучше разобрать эту тему?',
    'Дополнительная практика':'Можете прислать дополнительные задачи по теме?',
    'Обсудить результаты':'Хочу обсудить мои результаты и план занятий.',
  }[topic] || '');
  input.focus();
}

function renderProgress() {
  const checked = checkedTasks();
  $('#examResults').innerHTML = checked.filter(task => task.type === 'exam').map(task => taskRow(task, 'Результат')).join('') || empty('Результаты появятся после проверки пробника.');
  $('#checkedResults').innerHTML = checked.filter(task => task.type === 'homework').map(task => taskRow(task, 'Смотреть')).join('') || empty('Здесь появятся проверенные домашние задания.');
  $('#studyGoal').innerHTML = `<div class="student-row"><span class="stat-icon">${icon('target')}</span><div class="row-copy"><strong>${escape(preferences.focus || 'Подготовка к ЕГЭ')}</strong><small>Цель: ${escape(preferences.goal || '85+ баллов')}</small></div></div>`;
}

function showProfile() {
  showModal(ivan.name, ivan.grade, `<form id="profileForm"><label for="profileFocus">На чём ты сейчас сосредоточен?</label><input id="profileFocus" class="field" name="focus" maxlength="80" value="${escape(preferences.focus || 'Подготовка к ЕГЭ')}"><label for="profileGoal">Твоя цель</label><input id="profileGoal" class="field" name="goal" maxlength="80" value="${escape(preferences.goal || '85+ баллов')}"><label class="check-option"><input type="checkbox" name="large" ${preferences.large ? 'checked' : ''}> Увеличить текст</label><small class="muted">Цель и оформление сохраняются в этом браузере.</small></form>`, '<button class="btn btn-ghost" data-close>Закрыть</button><button class="btn btn-primary" type="submit" form="profileForm">Сохранить</button>');
  $('#profileForm').addEventListener('submit', event => {
    event.preventDefault();
    const fields = new FormData(event.target);
    preferences.focus = fields.get('focus').trim();
    preferences.goal = fields.get('goal').trim();
    preferences.large = fields.has('large');
    document.body.classList.toggle('student-large', preferences.large);
    savePreferences();
    closeModal();
    renderPage();
    toast('Настройки сохранены');
  });
}

function notice(event, title, detail, target, record) {
  notifications.unshift({id:event.id, title, detail, target, record, time:time(event.at)});
}

function renderBadges() {
  const count = [...tasks.values()].filter(activeTask).length;
  $('#taskBadge').textContent = count;
  $('#taskBadge').hidden = !count;
  const unread = notifications.filter(item => !readNotices.has(item.id));
  $('#notificationDot').hidden = !unread.length;
  const messages = unread.filter(item => item.target === 'messages').length;
  $('#messageBadge').textContent = messages;
  $('#messageBadge').hidden = !messages;
}

function showNotifications() {
  showModal('Уведомления', '', notifications.map(item => `<div class="student-row"><div class="row-copy"><strong>${escape(item.title)}</strong><small>${escape(item.detail || '')} · ${item.time}</small></div><button class="btn btn-soft" data-notice="${escape(item.id)}">${readNotices.has(item.id) ? 'Смотреть' : 'Открыть'}</button></div>`).join('') || empty('Новых событий пока нет.'), '<button class="btn btn-ghost" data-close>Закрыть</button>' + (notifications.some(item => !readNotices.has(item.id)) ? '<button class="btn btn-soft" id="readAll">Прочитать все</button>' : ''));
  $('#readAll')?.addEventListener('click', () => {
    notifications.forEach(item => readNotices.add(item.id));
    preferences.readNotices = [...readNotices];
    savePreferences();
    renderBadges();
    showNotifications();
  });
}

function applyEvent(event) {
  const d = event.data;
  if (d.childId !== ivan.id || seen.has(event.id)) return false;
  seen.add(event.id);
  const task = tasks.get(d.assignmentId);
  switch (event.type) {
    case 'assignment.created':
      tasks.set(d.assignmentId, {...d, id:d.assignmentId, status:'assigned'});
      notice(event, 'Новое задание', d.title, 'learning', d.assignmentId);
      break;
    case 'assignment.submitted':
      if (task) Object.assign(task, {status:'submitted', answer:d.answer, answerFiles:d.files});
      break;
    case 'assignment.reviewed':
      if (!task) return false;
      Object.assign(task, {status:d.status, comment:d.comment, score:d.score, maxScore:d.maxScore, reviewedAt:event.at});
      notice(event, d.status === 'revision' ? 'Работа возвращена на доработку' : 'Работа проверена', task.title, 'learning', task.id);
      break;
    case 'lesson.updated':
      d.lessons.forEach(lesson => lessons.set(lesson.id, lesson));
      notice(event, 'Расписание обновлено', d.lessons.length === 1 ? d.lessons[0].title : 'Обновлено занятий: ' + d.lessons.length, 'calendar');
      break;
    case 'schedule.requested':
      if (!lessons.has(d.lessonId)) return false;
      requests.set(d.requestId, {...d, id:d.requestId, source:event.source, status:d.kind === 'absence' ? 'sent' : 'pending'});
      break;
    case 'schedule.decided':
    case 'schedule.confirmed': {
      const request = requests.get(d.requestId);
      if (!request) return false;
      Object.assign(request, {status:d.status, date:d.date || request.date, time:d.time || request.time});
      const lesson = lessons.get(request.lessonId);
      if (d.status === 'confirmed' && lesson && d.date && d.time) Object.assign(lesson, {date:d.date, time:d.time});
      if (event.source !== 'student') notice(event, d.status === 'proposed' ? 'Предложено новое время' : 'Запрос по расписанию обновлён', request.lessonTitle, 'calendar');
      break;
    }
    case 'chat.message': {
      if (d.thread !== 'student' || !Object.hasOwn(dialogs, d.teacherId)) return false;
      dialogs[d.teacherId].messages.push({from:event.source, text:d.text, files:d.files, time:time(event.at)});
      if (event.source === 'teacher') {
        notice(event, 'Сообщение от преподавателя', d.text || d.files?.[0]?.name, 'messages', d.teacherId);
        if (page === 'messages' && activeDialog === d.teacherId && !document.hidden) {
          readNotices.add(event.id);
          preferences.readNotices = [...readNotices];
          savePreferences();
        }
      }
      break;
    }
    default:
      return false;
  }
  return true;
}

function renderPage() {
  const renderers = {home:renderHome, learning:renderLearning, calendar:renderCalendar, messages:renderMessages, progress:renderProgress};
  renderers[page]?.();
  renderBadges();
}

function receiveEvents(events) {
  let changed = false;
  for (const event of events) changed = applyEvent(event) || changed;
  if (changed) renderPage();
}

async function publish(type, data) {
  const event = await RepetBridge.publish(type, {...data, childId:ivan.id});
  receiveEvents([event]);
}

function selectDialog(id) {
  activeDialog = id;
  const messageNotices = notifications.filter(item => item.target === 'messages' && item.record === id && !readNotices.has(item.id));
  if (messageNotices.length) {
    messageNotices.forEach(item => readNotices.add(item.id));
    preferences.readNotices = [...readNotices];
    savePreferences();
  }
}

function chooseKind(value) {
  if (kind !== value) {
    kind = value;
    $('#learningSearch').value = '';
    $('#subjectFilter').value = '';
  }
}

$('#menuToggle').addEventListener('click', () => $('#nav').classList.toggle('open'));
$('#modalClose').addEventListener('click', closeModal);
$('#modalBackdrop').addEventListener('click', event => { if (event.target.id === 'modalBackdrop') closeModal(); });
$('#notificationsBtn').addEventListener('click', showNotifications);
$('#profileBtn').addEventListener('click', showProfile);
$('#learningSearch').addEventListener('input', renderLearning);
$('#subjectFilter').addEventListener('change', renderLearning);
$('#favoritesOnly').addEventListener('change', renderLearning);
$('#calendarPrev').addEventListener('click', () => navigateCalendar(-1));
$('#calendarNext').addEventListener('click', () => navigateCalendar(1));
$('#calendarToday').addEventListener('click', () => { calendarDate = selectedDate = demoToday; renderCalendar(); });
$('#absenceButton').addEventListener('click', () => scheduleForm('absence'));
$('#chatAttach').addEventListener('click', () => $('#chatFile').click());
$('#chatFile').addEventListener('change', () => { $('#chatFileQueue').textContent = [...$('#chatFile').files].map(file => file.name).join(' · '); });
$('#chatForm').addEventListener('submit', event => {
  event.preventDefault();
  const input = $('#chatInput');
  const text = input.value.trim();
  const fileInput = $('#chatFile');
  const files = [...fileInput.files];
  const teacherId = activeDialog;
  if (!text && !files.length) return;
  send(event.submitter, async () => {
    await publish('chat.message', {thread:'student', teacherId, text, files:await uploadFiles(files)});
    if (input.value.trim() === text) input.value = '';
    if (files.every((file,index) => file === fileInput.files[index]) && files.length === fileInput.files.length) {
      fileInput.value = '';
      $('#chatFileQueue').textContent = '';
    }
  });
});
$('#reflectionForm').addEventListener('submit', event => {
  event.preventDefault();
  preferences.reflection = Object.fromEntries(new FormData(event.target));
  savePreferences();
  toast('Заметки сохранены');
});

document.addEventListener('click', event => {
  const control = event.target.closest('button, a[data-go]');
  if (!control) return;
  const d = control.dataset;
  if (d.go) {
    event.preventDefault();
    if (d.go === 'messages') selectDialog(activeDialog);
    if (d.go === 'learning') chooseKind('reviewQueue' in d ? 'submitted' : 'homework');
    setPage(d.go, {focus:true});
  } else if (d.kind) {
    chooseKind(d.kind);
    renderLearning();
    ($$('[data-kind]').find(button => button.dataset.kind === d.kind) || $('#learningSearch')).focus();
  } else if (d.task) {
    openTask(d.task);
  } else if (d.lesson) {
    openLesson(d.lesson);
  } else if (d.date) {
    calendarDate = selectedDate = d.date;
    renderCalendar();
    $(`[data-date="${selectedDate}"]`)?.focus();
  } else if (d.view) {
    calendarView = d.view;
    renderCalendar();
  } else if (d.reschedule) {
    const lesson = lessons.get(d.reschedule);
    if (lesson) scheduleForm('reschedule', lesson);
  } else if (d.scheduleAction) {
    const request = requests.get(d.request);
    if (!request || request.status !== 'proposed') return;
    send(control, async () => {
      await publish('schedule.confirmed', {requestId:request.id, lessonId:request.lessonId, kind:request.kind, status:d.scheduleAction, date:request.date, time:request.time});
      toast(d.scheduleAction === 'confirmed' ? 'Новое время в календаре' : 'Преподаватель получит ответ');
    });
  } else if (d.dialog) {
    selectDialog(d.dialog);
    renderMessages();
    renderBadges();
    $(`[data-dialog="${activeDialog}"]`)?.focus();
  } else if (d.compose) {
    compose(d.compose);
  } else if (d.material) {
    const material = materials.find(item => item.id === d.material);
    showModal(material.title, material.subject, `<p>${escape(material.text)}</p>`, '<button class="btn btn-soft" data-close>Готово</button>');
  } else if (d.favorite) {
    const favorites = new Set(preferences.favorites || []);
    if (favorites.has(d.favorite)) favorites.delete(d.favorite);
    else favorites.add(d.favorite);
    preferences.favorites = [...favorites];
    savePreferences();
    renderLearning();
    $(`[data-favorite="${d.favorite}"]`)?.focus();
  } else if (d.notice) {
    const item = notifications.find(notice => notice.id === d.notice);
    if (!item) return;
    readNotices.add(item.id);
    preferences.readNotices = [...readNotices];
    savePreferences();
    if (item.target === 'messages') selectDialog(item.record);
    closeModal();
    setPage(item.target);
    if (item.target === 'learning' && item.record) openTask(item.record);
  } else if ('profile' in d) {
    showProfile();
  } else if ('close' in d) {
    closeModal();
  }
});

$$('.tab-page h1').forEach(heading => { heading.tabIndex = -1; });
document.body.classList.toggle('student-large', Boolean(preferences.large));
$('#reflectionUnderstood').value = preferences.reflection?.understood || '';
$('#reflectionQuestions').value = preferences.reflection?.questions || '';
window.addEventListener('hashchange', restorePage);
restorePage();
RepetBridge.connect('student', receiveEvents);
