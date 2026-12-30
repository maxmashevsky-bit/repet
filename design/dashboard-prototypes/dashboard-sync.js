(() => {
  const ivan = Object.freeze({
    id: 'ivan', name: 'Иван Орлов', grade: '11 класс', subject: 'Физика · ЕГЭ',
    parent: 'Дмитрий Орлов', parentEmail: 'd.orlov@example.ru', teacher: 'Алексей Петров',
  });
  const firstTask = Object.freeze({
    id: 'ivan-electricity', childId: ivan.id, type: 'homework', subject: 'Физика',
    title: 'Электричество · задачи 13–16', dueISO: '2026-12-02', dueTime: '20:00',
    condition: 'Реши задачи 13–16 на последовательное и параллельное соединение. Покажи, как ты упростил схему, и запиши ответ с единицами измерения.',
    details: 'Четыре задачи на соединение резисторов',
  });
  const lessons = [
    {id:'l3', date:'2026-12-01', time:'16:00', duration:90, title:ivan.subject, note:'Электричество', format:'Онлайн', status:'scheduled'},
    {id:'l7', date:'2026-12-04', time:'18:00', duration:90, title:ivan.subject, note:'Задачи на электричество', format:'Онлайн', status:'scheduled'},
  ];
  const uploaded = new WeakMap();
  const busy = new WeakSet();
  const fileURL = file => typeof file?.url === 'string' && /^\/demo-api\/files\/[a-f0-9]{32}$/.test(file.url) ? file.url : '';
  const time = at => new Date(at).toLocaleTimeString('ru-RU', {hour:'2-digit', minute:'2-digit', timeZone:'Europe/Moscow'});
  const date = iso => new Intl.DateTimeFormat('ru-RU', {day:'numeric',month:'long',timeZone:'Europe/Moscow'}).format(new Date(iso + 'T12:00:00+03:00'));
  const due = task => [task.dueISO && date(task.dueISO), task.dueTime].filter(Boolean).join(', ') || 'Без срока';

  function fileLinks(files, escape) {
    return (files || []).map(file => {
      const name = escape(typeof file === 'string' ? file : file.name);
      const url = fileURL(file);
      return url
        ? `<a class="shared-file" href="${url}" download>${name}</a>`
        : `<span class="shared-file shared-file-example">${name}</span>`;
    }).join('');
  }

  async function uploadFiles(files) {
    const list = Array.from(files);
    if (list.length > 5) throw new Error('Можно прикрепить до пяти файлов.');
    if (list.some(file => !file.size || file.size > 10 * 1024 * 1024)) {
      throw new Error('Размер каждого файла должен быть от 1 байта до 10 МБ.');
    }
    return Promise.all(list.map(file => {
      if (!uploaded.has(file)) {
        uploaded.set(file, RepetBridge.upload(file).catch(error => {
          uploaded.delete(file);
          throw error;
        }));
      }
      return uploaded.get(file);
    }));
  }

  async function send(control, operation) {
    if (busy.has(control)) return;
    busy.add(control);
    control.disabled = true;
    control.setAttribute('aria-busy', 'true');
    try {
      await operation();
    } catch (error) {
      toast(error.message || 'Не удалось отправить. Попробуй ещё раз.');
    } finally {
      busy.delete(control);
      control.disabled = false;
      control.removeAttribute('aria-busy');
    }
  }

  window.RepetDemo = {ivan, firstTask, lessons, time, date, due, fileLinks, uploadFiles, send};
})();
