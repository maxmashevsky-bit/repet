(() => {
  const api = '/demo-api';
  const http = ['http:', 'https:'].includes(location.protocol);
  let role, scope, receive, cursor = 0, pendingRead, timer, notice;
  let mode = 'offline';
  let channel;

  function showConnection(connected) {
    mode = connected ? 'server' : 'offline';
    document.querySelectorAll('[data-sync-status]').forEach(element => {
      if (element.dataset.state === mode) return;
      element.dataset.state = mode;
      element.textContent = connected ? 'Синхронизация включена' : 'Ожидаем подключения';
    });
    if (connected) {
      notice?.remove();
      notice = null;
      return;
    }
    if (notice || !role || document.querySelector('[data-sync-status]')) return;
    notice = document.createElement('aside');
    notice.className = 'inline-note';
    notice.setAttribute('role', 'status');
    const link = document.createElement('a');
    link.textContent = 'Открыть связанный кабинет';
    link.href = 'http://127.0.0.1:8765/' + role + '.html' + location.search + location.hash;
    notice.append('Для обмена заявками, сообщениями и файлами запустите server.py. ', link);
    document.querySelector('main')?.prepend(notice);
  }

  async function request(path, options = {}) {
    if (!http) throw new Error('Для отправки откройте кабинет через локальный сервер.');
    let response;
    try {
      response = await fetch(api + path, {cache: 'no-store', signal: AbortSignal.timeout(10000), ...options});
    } catch {
      showConnection(false);
      throw new Error('Связь с сервером прервалась. Повторите отправку после подключения.');
    }
    const isJson = response.headers.get('content-type')?.includes('application/json');
    const body = isJson ? await response.json() : null;
    if (!response.ok || !isJson) {
      if (!isJson || response.status >= 500) showConnection(false);
      throw new Error(body?.error || 'Для обмена между кабинетами откройте страницу через server.py.');
    }
    showConnection(true);
    return body;
  }

  async function readEvents() {
    let page;
    do {
      const query = new URLSearchParams({after: cursor, role, ...(scope ? {scope} : {})});
      page = await request('/events?' + query);
      if (page.events.length) await receive(page.events);
      cursor = page.cursor;
    } while (page.hasMore);
  }

  function refresh() {
    if (!http || !receive) return Promise.resolve();
    if (!pendingRead) {
      clearTimeout(timer);
      pendingRead = readEvents().catch(error => {
        if (mode === 'server') console.error('Не удалось применить события кабинета', error);
      }).finally(() => {
        pendingRead = null;
        timer = setTimeout(refresh, mode === 'offline' ? 8000 : document.hidden ? 2000 : 750);
      });
    }
    return pendingRead;
  }

  function connect(source, callback, profile) {
    role = source;
    scope = profile;
    receive = callback;
    if (!http) {
      showConnection(false);
      return;
    }
    if ('BroadcastChannel' in window) {
      channel = new BroadcastChannel('repet-dashboard-events');
      channel.onmessage = refresh;
    }
    window.addEventListener('focus', refresh);
    window.addEventListener('online', refresh);
    document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
    return refresh();
  }

  const pendingEvents = new Map();
  async function publish(type, data) {
    const key = JSON.stringify([type, data]);
    if (!pendingEvents.has(key)) {
      pendingEvents.set(key, {id: crypto.randomUUID(), source: role, type, data, at: new Date().toISOString()});
    }
    const event = pendingEvents.get(key);
    const saved = await request('/events', {
      method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(event)
    });
    pendingEvents.delete(key);
    channel?.postMessage(saved.id);
    refresh();
    return saved;
  }

  async function upload(file) {
    if (file.size > 10 * 1024 * 1024) throw new Error('Выберите файл размером до 10 МБ.');
    return request('/files', {
      method: 'POST',
      headers: {'Content-Type': file.type || 'application/octet-stream', 'X-File-Name': encodeURIComponent(file.name)},
      body: file
    });
  }

  window.RepetBridge = {connect, publish, upload, status: async () => { await refresh(); return mode; }};
})();
