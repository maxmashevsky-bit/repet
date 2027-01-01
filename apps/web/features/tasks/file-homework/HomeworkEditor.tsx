"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { calendarApi } from "../../../shared/api/calendar";
import { fileHomeworkApi, type HomeworkDocument, type HomeworkKind, type HomeworkQuestion, type HomeworkTemplate } from "../../../shared/api/file-homework";
import { useWorkspace } from "../../app-shell/AppShell";
import { BrandMark } from "../../ui/Brand";
import { Icon } from "../../ui/Icon";
import { Select } from "../../ui/Select";
import { HomeworkSheet } from "./HomeworkSheet";
import { useHomeworkAutosave } from "./useHomeworkAutosave";
import styles from "./Homework.module.css";

const presets = [
  { title: "Смешанная работа", test: 10, written: 5 },
  { title: "Только тест", test: 10, written: 0 },
  { title: "Только письменные решения", test: 0, written: 5 },
  { title: "ЕГЭ · Профиль", test: 12, written: 7 },
  { title: "ОГЭ", test: 19, written: 6 },
  { title: "ЕГЭ · База", test: 21, written: 0 },
];
const kinds: Record<HomeworkKind, string> = { numeric: "Число", text: "Короткий текст", long_text: "Развёрнутый ответ" };
const max = 100;
function dateInput(value?: string) {
  if (!value) return "";
  const time = new Date(value);
  return new Date(time.getTime() - time.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}
const displayError = (reason: unknown) => reason instanceof Error ? reason.message : "Не удалось выполнить действие.";
const blankQuestion = (type: HomeworkKind): HomeworkQuestion => ({ id: crypto.randomUUID(), type, prompt: "" });
const questionsFor = (test: number, written: number) => [
  ...Array.from({ length: test }, () => blankQuestion("numeric")),
  ...Array.from({ length: written }, () => blankQuestion("long_text")),
];

function Counter({ label, value, limit, change }: { label: string; value: number; limit: number; change: (n: number) => void }) {
  const [entry, setEntry] = useState<string>();
  function commit() {
    if (entry !== undefined && entry !== "" && Number.isInteger(Number(entry))) change(Math.max(0, Math.min(Number(entry), limit)));
    setEntry(undefined);
  }
  return <div className={styles.stack}>
    <strong>{label}</strong>
    <div className={styles.counter}>
      <button className="secondary" type="button" aria-label={`Уменьшить — ${label}`} onClick={() => change(value - 1)} disabled={value === 0}>−</button>
      <input type="number" min={0} max={limit} aria-label={label} value={entry ?? value} onChange={e => setEntry(e.target.value)}
        onBlur={commit} onKeyDown={e => { if (e.key === "Enter") e.currentTarget.blur(); }} />
      <button className="secondary" type="button" aria-label={`Увеличить — ${label}`} onClick={() => change(value + 1)} disabled={value === limit}>+</button>
    </div>
  </div>;
}

export function HomeworkEditor() {
  const { dashboard } = useWorkspace();
  const search = useSearchParams();
  if (dashboard.user.role !== "tutor") return <p role="alert">Конструктор доступен преподавателю.</p>;
  return <Editor key={dashboard.user.id} initialID={search.get("template") ?? ""} lesson={search.get("fromLesson") ?? ""} student={search.get("student") ?? ""} />;
}

function Editor({ initialID, lesson, student }: { initialID: string; lesson: string; student: string }) {
  const { dashboard, refresh } = useWorkspace();
  const [template, setTemplate] = useState<HomeworkTemplate>();
  const [startID] = useState(initialID);
  const [templateID, setTemplateID] = useState(startID);
  const [doc, setDoc] = useState<HomeworkDocument>({ title: "", note: "", first: 1, questions: [] });
  const [loading, setLoading] = useState(true);
  const [initialError, setInitialError] = useState("");
  const [retry, setRetry] = useState(0);
  const [tab, setTab] = useState("Параметры");
  const [preset, setPreset] = useState(presets[0].title);
  const [selected, setSelected] = useState<string>();
  const [undo, setUndo] = useState<HomeworkQuestion[][]>([]);
  const [file, setFile] = useState<File>();
  const [removeFile, setRemoveFile] = useState(false);
  const [library, setLibrary] = useState(false);
  const [saveKey, setSaveKey] = useState(0);
  const [lastSaved, setLastSaved] = useState(0);
  const saved = useRef<HomeworkTemplate | undefined>(undefined);
  const [lessonLinked, setLessonLinked] = useState(Boolean(lesson && student));
  const [due, setDue] = useState("");
  const [students, setStudents] = useState(student ? [student] : []);
  const [group, setGroup] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [issued, setIssued] = useState<string[]>([]);
  const issueRequest = useRef<{ payload: string; id: string } | undefined>(undefined);
  const [bulk, setBulk] = useState<string>();
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(0);
  const [results, setResults] = useState<HomeworkTemplate[]>([]);
  const [more, setMore] = useState(false);
  const [libraryRetry, setLibraryRetry] = useState(0);
  const [libraryError, setLibraryError] = useState("");
  const [history, setHistory] = useState<HomeworkTemplate>();
  const effectiveFile = removeFile ? undefined : template?.file;
  const dirty = saveKey !== lastSaved;
  const test = doc.questions.filter(q => q.type !== "long_text");
  const manual = doc.questions.length - test.length;
  const studentLinks = dashboard.relations.filter(r => r.status === "active");
  const index = doc.questions.findIndex(q => q.id === selected);
  const current = doc.questions[index];

  useEffect(() => {
    const controller = new AbortController();
    async function initial() {
      if (startID) {
        const loaded = await fileHomeworkApi.template(startID, 0, controller.signal);
        if (controller.signal.aborted) return;
        saved.current = loaded;
        setTemplate(loaded);
        setTemplateID(loaded.id);
        setDoc(loaded.document);
        setPreset("Свой вариант");
        setLibrary(loaded.in_library);
        setDue(dateInput(loaded.settings.due_at));
        if (!lesson || !student) {
          setStudents(loaded.settings.student_ids ?? []);
          setGroup((loaded.settings.student_ids?.length ?? 0) > 1);
        }
      } else {
        const work = lesson && student ? await calendarApi.workflow(lesson, controller.signal).catch(() => undefined) : undefined;
        if (controller.signal.aborted) return;
        setTemplateID(crypto.randomUUID());
        setDoc({ title: work?.topic ? `ДЗ · ${work.topic}`.slice(0, 160) : "", note: "", first: 1, questions: questionsFor(10, 5) });
      }
      setLoading(false);
    }
    void initial().catch(reason => {
      if (controller.signal.aborted) return;
      setInitialError(displayError(reason)); setLoading(false);
    });
    return () => controller.abort();
  }, [startID, lesson, retry, student]);

  useEffect(() => {
    if (tab !== "Библиотека") return;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => {
      void fileHomeworkApi.templates(query, page * 20, controller.signal).then(result => {
        if (controller.signal.aborted) return;
        setResults(result.templates); setMore(result.has_more); setLibraryError("");
      }).catch(reason => { if (!controller.signal.aborted) setLibraryError(displayError(reason)); });
    }, 200);
    return () => { controller.abort(); window.clearTimeout(timeout); };
  }, [libraryRetry, page, query, tab]);

  const save = useCallback(async () => {
    const out = await fileHomeworkApi.saveTemplate(templateID, { revision: saved.current?.revision ?? 0, document: doc, settings: { due_at: due ? new Date(due).toISOString() : undefined, student_ids: students }, library, remove_file: removeFile }, file);
    saved.current = out;
    setTemplate(out);
    setLastSaved(saveKey);
    if (file) setFile(currentFile => currentFile === file ? undefined : currentFile);
    if (removeFile) setRemoveFile(false);
    const url = new URL(window.location.href);
    if (url.searchParams.get("template") !== out.id) {
      url.searchParams.set("template", out.id);
      window.history.replaceState(null, "", url);
    }
  }, [doc, due, file, library, removeFile, saveKey, students, templateID]);
  const autosave = useHomeworkAutosave(dirty, Boolean(templateID) && !loading && !busy, save, saveKey);

  function modify(update: Partial<HomeworkDocument>) {
    setDoc(old => ({ ...old, ...update }));
    setSaveKey(value => value + 1);
    setIssued([]);
    setError("");
  }
  function changeQuestions(questions: HomeworkQuestion[], remember = false) {
    if (remember) setPreset("Свой вариант");
    if (remember) setUndo(old => [...old.slice(-9), doc.questions]);
    modify({ questions });
  }
  function changeCount(type: HomeworkKind, n: number) {
    const testType = type !== "long_text";
    const have = testType ? test.length : manual;
    if (n === have) return;
    setPreset("Свой вариант");
    if (n > have) {
      const insert = testType ? doc.questions.reduce((last, q, i) => q.type === "long_text" ? last : i + 1, 0) : doc.questions.length;
      const questions = [...doc.questions];
      questions.splice(insert, 0, ...Array.from({ length: n - have }, () => blankQuestion(type)));
      changeQuestions(questions, true);
      return;
    }
    const removed = doc.questions.filter(q => (q.type !== "long_text") === testType).slice(n);
    if (removed.some(q => q.key || q.prompt) && !window.confirm("Уменьшить количество и убрать заполненные номера? Изменение можно отменить.")) return;
    changeQuestions(doc.questions.filter(q => !removed.includes(q)), true);
  }
  function choosePreset(title: string) {
    const choice = presets.find(p => p.title === title);
    if (!choice) return;
    if (doc.questions.some(q => q.key || q.prompt) && !window.confirm("Шаблон заменит текущие номера и ответы. Продолжить?")) return;
    changeQuestions(questionsFor(choice.test, choice.written), true);
    setPreset(title);
  }
  function updateQuestion(update: Partial<HomeworkQuestion>) {
    if (!current) return;
    const next = { ...current, ...update };
    if (next.type === "long_text") delete next.key;
    if (next.type !== current.type) setPreset("Свой вариант");
    changeQuestions(doc.questions.map((q, i) => i === index ? next : q), next.type !== current.type);
  }
  function move(to: number) {
    if (!current || to < 0 || to >= doc.questions.length || to === index) return;
    const next = [...doc.questions];
    next.splice(index, 1);
    next.splice(to, 0, current);
    changeQuestions(next, true);
  }
  function chooseFile(next?: File) {
    if (!next) return;
    if (next.size > 5 * 1024 * 1024 || !/\.(pdf|jpe?g|png)$/i.test(next.name)) {
      setError("Выберите PDF, PNG или JPEG размером до 5 МБ."); return;
    }
    if ((file || effectiveFile) && test.some(q => q.key) && !window.confirm("Заменить лист? Перед выдачей проверьте, что правильные ответы соответствуют новому файлу.")) return;
    setFile(next);
    setRemoveFile(false);
    modify({ title: doc.title.trim() || next.name.replace(/\.[^.]+$/, "").slice(0, 160) });
  }
  function applyBulk() {
    const values = (bulk ?? "").replaceAll("\r", "").replace(/\n$/, "").split(/[\n\t]/).map(value => value.trim());
    if (values.length !== test.length || values.some(value => !value || value.length > 250)) {
      setError(`Вставьте ровно ${test.length} непустых строк. Пропущенные строки не сдвигают номера.`); return;
    }
    const keys = new Map(test.map((q, i) => [q.id, values[i]]));
    setUndo(old => [...old.slice(-9), doc.questions]);
    modify({ questions: doc.questions.map(q => keys.has(q.id) ? { ...q, key: keys.get(q.id) } : q) });
    setBulk(undefined);
  }
  async function issue() {
    if (busy || autosave.saving) return;
    if (!doc.title.trim() || !students.length || !due || new Date(due).getTime() <= Date.now() || !doc.questions.length) {
      setError("Заполните название, выберите учеников, задания и будущий срок сдачи."); return;
    }
    const invalid = doc.questions.findIndex(q => (!(file || effectiveFile) && !q.prompt.trim()) || (q.type !== "long_text" && !q.key?.trim()));
    if (invalid >= 0) { setError(`Проверьте условие и правильный ответ в №${doc.first + invalid}.`); return; }
    setBusy(true);
    setError("");
    try {
      if (!await autosave.flush() || !saved.current) return;
      const payload = {
        revision: saved.current.revision, student_ids: students,
        due_at: new Date(due).toISOString(), lesson_id: lessonLinked ? lesson : undefined,
      };
      const signature = JSON.stringify(payload);
      if (issueRequest.current?.payload !== signature) issueRequest.current = { payload: signature, id: crypto.randomUUID() };
      const result = await fileHomeworkApi.issue(templateID, { ...payload, request_id: issueRequest.current.id });
      setIssued(result.assignment_ids);
      setLessonLinked(false);
      await refresh("notifications");
    } catch (reason) { setError(displayError(reason)); } finally { setBusy(false); }
  }
  async function openTemplate(item: HomeworkTemplate, copy: boolean) {
    if (dirty && !await autosave.flush()) return;
    setBusy(true);
    setError("");
    try {
      const next = copy ? await fileHomeworkApi.copy(item.id) : await fileHomeworkApi.template(item.id);
      saved.current = next;
      setTemplate(next); setTemplateID(next.id); setDoc(next.document); setLibrary(next.in_library);
      setSelected(undefined);
      setBulk(undefined);
      setDue(dateInput(next.settings.due_at));
      if (!lessonLinked) {
        const recipients = next.settings.student_ids ?? [];
        setStudents(recipients);
        setGroup(recipients.length > 1);
      }
      setPreset("Свой вариант"); setTab("Параметры"); setUndo([]); setHistory(undefined); setIssued([]);
      const url = new URL(window.location.href); url.searchParams.set("template", next.id); window.history.replaceState(null, "", url);
    } catch (reason) { setError(displayError(reason)); } finally { setBusy(false); }
  }
  async function showVersion(n: number) {
    setError("");
    try { setHistory(await fileHomeworkApi.template(templateID, n)); }
    catch (reason) { setError(displayError(reason)); }
  }
  function editNumber(id: string) { setSelected(id); setTab("Задания и ответы"); }

  if (loading) return <p role="status">Загружаем редактор…</p>;
  if (initialError) return <div className={styles.stack}><p role="alert">{initialError}</p><button className="secondary" type="button" onClick={() => { setInitialError(""); setLoading(true); setRetry(n => n + 1); }}>Повторить</button></div>;
  return <section className={styles.page}>
    <div className={styles.heading}>
      <div><Link className="inline-link" href="/tasks">← К заданиям</Link><h1>Работа из файла</h1></div>
      <div className={styles.inline}>
        <button type="button" className="secondary" onClick={() => setTab("Библиотека")}><Icon name="book" size={17} />Библиотека</button>
        <button type="button" className="secondary" disabled={library || !doc.title.trim()} onClick={() => { setLibrary(true); setSaveKey(value => value + 1); }}>
          {library ? "В библиотеке" : "Сохранить в библиотеку"}
        </button>
      </div>
    </div>
    <div className="tabs" aria-label="Разделы редактора">
      {["Параметры", "Задания и ответы", "Предпросмотр", "Библиотека"].map(label =>
        <button type="button" key={label} className={tab === label ? "active" : ""} aria-pressed={tab === label} onClick={() => setTab(label)}>{label}</button>)}
    </div>
    {error ? <p className="field-error" role="alert">{error}</p> : null}
    {tab === "Библиотека" ? <section className={`panel ${styles.stack}`}>
      <h2>Сохранённые варианты и черновики</h2>
      <label>Поиск по названию<input value={query} onChange={e => { setQuery(e.target.value); setPage(0); }} /></label>
      {libraryError ? <div className={styles.inline}><p role="alert">{libraryError}</p><button type="button" className="secondary" onClick={() => setLibraryRetry(n => n + 1)}>Повторить</button></div> : null}
      {!results.length && !libraryError ? <p className="muted">По этому запросу вариантов нет.</p> : null}
      {results.map(item => <div className={styles.row} key={item.id}>
        <span><strong>{item.document.title || "Без названия"}</strong> · {item.in_library ? "Вариант" : "Черновик"} · Версия {item.revision}</span>
        <button type="button" className="secondary" disabled={busy || autosave.saving} onClick={() => void openTemplate(item, false)}>Открыть</button>
        <button type="button" className="secondary" disabled={busy || autosave.saving} onClick={() => void openTemplate(item, true)}>Скопировать</button>
      </div>)}
      <div className={styles.inline}>
        {page > 0 ? <button type="button" className="secondary" onClick={() => setPage(n => n - 1)}>Предыдущие</button> : null}
        {more ? <button type="button" className="secondary" onClick={() => setPage(n => n + 1)}>Следующие</button> : null}
      </div>
    </section> : null}
    {tab === "Параметры" || tab === "Задания и ответы" ? <div className={styles.columns}>
      <div className={styles.stack}>
        {tab === "Параметры" ? <>
          <section className={`panel ${styles.stack}`}>
            <div className={`${styles.inline} ${styles.spread}`}><h2>Состав работы</h2>
              <Select value={preset} aria-label="Шаблон работы" onChange={e => choosePreset(e.target.value)}>
                {preset === "Свой вариант" ? <option>Свой вариант</option> : null}
                {presets.map(p => <option key={p.title}>{p.title}</option>)}
              </Select>
            </div>
            <div className={styles.split}>
              <Counter label="Тестовые задания" value={test.length} limit={max - manual} change={n => changeCount("numeric", n)} />
              <Counter label="Развёрнутые ответы" value={manual} limit={max - test.length} change={n => changeCount("long_text", n)} />
            </div>
            <div className={styles.inline}>
              <label>Нумерация с<input type="number" min={1} max={9999} value={doc.first} onChange={e => modify({ first: Math.max(1, Math.min(9999, Math.trunc(Number(e.target.value)))) })} /></label>
              <button type="button" className="secondary" onClick={() => setTab("Задания и ответы")}>Изменить задания</button>
            </div>
          </section>
          <section className={`panel ${styles.stack}`}>
            <h2>Условия и срок</h2>
            <label>Лист заданий (PDF, PNG или JPEG)<input type="file" accept=".pdf,.png,.jpg,.jpeg" disabled={autosave.saving}
              onChange={e => { chooseFile(e.target.files?.[0]); e.target.value = ""; }} /></label>
            {file || effectiveFile ? <div className={styles.row}><strong>{file?.name ?? effectiveFile?.name}</strong>
              <button type="button" className="secondary" onClick={() => setTab("Предпросмотр")}>Посмотреть</button>
              <button type="button" className="secondary" disabled={autosave.saving} onClick={() => { setFile(undefined); setRemoveFile(true); modify({}); }}>Убрать файл</button>
            </div> : null}
            <label>Название работы<input value={doc.title} maxLength={160} onChange={e => modify({ title: e.target.value })} /></label>
            <label>Срок сдачи<input type="datetime-local" value={due} onChange={e => { setDue(e.target.value); modify({}); }} /></label>
            <label>Комментарий ученику<textarea rows={3} value={doc.note} maxLength={2000} onChange={e => modify({ note: e.target.value })} /></label>
          </section>
        </> : <section className={`panel ${styles.stack}`}>
          <h2>Редактирование номеров</h2>
          <div className={styles.inline}>
            <button type="button" className="secondary" disabled={doc.questions.length >= max} onClick={() => {
              const q = blankQuestion("numeric"); changeQuestions([...doc.questions, q], true); setSelected(q.id);
            }}>Добавить номер</button>
            {undo.length ? <button type="button" className="secondary" onClick={() => {
              changeQuestions(undo[undo.length - 1]); setUndo(old => old.slice(0, -1));
            }}>Отменить изменение состава</button> : null}
          </div>
          {current ? <>
            <h3>№{doc.first + index}</h3>
            <label>Тип ответа<Select value={current.type} onChange={e => {
              const type = e.target.value as HomeworkKind;
              if (type !== "long_text" || !current.key || window.confirm("Убрать ключ и передать номер на ручную проверку?")) updateQuestion({ type });
            }}>{Object.entries(kinds).map(([type, label]) => <option key={type} value={type}>{label}</option>)}</Select></label>
            <label>Условие номера<textarea value={current.prompt} maxLength={1000} rows={3} onChange={e => updateQuestion({ prompt: e.target.value })} /></label>
            {current.type !== "long_text" ? <label>Правильный ответ<input maxLength={250} value={current.key ?? ""} onChange={e => updateQuestion({ key: e.target.value })} placeholder="Варианты ответа через |" /></label> : null}
            <div className={styles.inline}>
              <button type="button" className="secondary" disabled={index === 0} onClick={() => move(index - 1)}>Выше</button>
              <button type="button" className="secondary" disabled={index === doc.questions.length - 1} onClick={() => move(index + 1)}>Ниже</button>
              <button type="button" className="secondary" disabled={doc.questions.length >= max} onClick={() => {
                const copy = { ...current, id: crypto.randomUUID() }; const next = [...doc.questions]; next.splice(index + 1, 0, copy);
                changeQuestions(next, true); setSelected(copy.id);
              }}>Дублировать</button>
              <button type="button" className="secondary" onClick={() => {
                if (window.confirm(`Удалить №${doc.first + index}?`)) changeQuestions(doc.questions.filter(q => q.id !== current.id), true);
              }}>Удалить</button>
            </div>
          </> : <p className="muted">Выберите номер на карте.</p>}
        </section>}
      </div>
      <aside className={styles.stack}>
        <div className={`hero-card ${styles.summary}`}>
          <BrandMark decorative /><p>Всего заданий</p><p className={styles.total}>{doc.questions.length}</p>
          <p>Тест · {test.length}　Развёрнутые ответы · {manual}</p>
        </div>
        <section className={`panel ${styles.stack}`}>
          <h2>Номера заданий</h2>
          <div className={styles.numberMap}>{doc.questions.map((q, i) => <button key={q.id} type="button"
            aria-label={`Редактировать №${doc.first + i}`} aria-pressed={tab === "Задания и ответы" && selected === q.id}
            className={`${q.type === "long_text" ? styles.manual : ""} ${tab === "Задания и ответы" && selected === q.id ? styles.selected : ""}`}
            onClick={() => editNumber(q.id)}>{doc.first + i}</button>)}</div>
          <div className={styles.inline}><span className={styles.badge}>Тест</span><span className={`${styles.badge} ${styles.manual}`}>Письменное</span></div>
          {test.length ? <div className={`${styles.inline} ${styles.spread}`}>
            <strong>Ключи · {test.filter(q => q.key?.trim()).length} из {test.length}</strong>
            <button type="button" className="secondary" onClick={() => setBulk(test.map(q => q.key ?? "").join("\n"))}>Вставить ответы</button>
          </div> : null}
          {bulk !== undefined && test.length > 0 ? <div className={styles.stack}>
            <label>Правильные ответы по одному в строке<textarea rows={5} value={bulk} onChange={e => setBulk(e.target.value)} /></label>
            <div className={styles.inline}><button type="button" onClick={applyBulk}>Применить ключи</button>
              <button type="button" className="secondary" onClick={() => setBulk(undefined)}>Закрыть</button></div>
            <p className="muted">Порядок тестовых номеров · {doc.questions.flatMap((q, i) => q.type !== "long_text" ? [doc.first + i] : []).join(", ")}</p>
          </div> : null}
        </section>
        <section className={`panel ${styles.stack}`}>
          {lessonLinked ? <p className="notice">После выдачи напоминание по уроку закроется. <button className="secondary" type="button" onClick={() => setLessonLinked(false)}>Отвязать урок</button></p> : null}
          {!group ? <label>Ученик<Select aria-label="Ученик" value={students[0] ?? ""} onChange={e => { setStudents(e.target.value ? [e.target.value] : []); modify({}); }}>
            <option value="">Выберите ученика</option>
            {studentLinks.map(r => <option key={r.id} value={r.student_id}>{dashboard.conversations.find(c => c.student_id === r.student_id)?.student_name ?? r.student_id}</option>)}
          </Select></label> : <fieldset className={styles.checks}><legend>Ученики</legend>
            {studentLinks.map(r => <label className={styles.checkbox} key={r.id}><input type="checkbox" checked={students.includes(r.student_id)}
              onChange={e => { setStudents(old => e.target.checked ? [...old, r.student_id] : old.filter(id => id !== r.student_id)); modify({}); }} />
              {dashboard.conversations.find(c => c.student_id === r.student_id)?.student_name ?? r.student_id}</label>)}
          </fieldset>}
          {!lessonLinked && studentLinks.length > 1 ? <label className={styles.checkbox}><input type="checkbox" checked={group} onChange={e => {
            setGroup(e.target.checked); if (!e.target.checked) setStudents(old => old.slice(0, 1)); modify({});
          }} /> Выдать нескольким ученикам</label> : null}
          <button type="button" className="secondary" onClick={() => setTab("Предпросмотр")}>Предпросмотр</button>
          <button type="button" disabled={busy || autosave.saving || issued.length > 0 || (lessonLinked && students[0] !== student)} onClick={() => void issue()}>
            {busy ? "Выдаём…" : "Выдать задание"}
          </button>
          {lessonLinked && students[0] !== student ? <p className="muted">Выберите ученика занятия или отвяжите урок.</p> : null}
          {issued.length ? <div role="status"><p>Задание выдано · {issued.length}</p>{issued.map((id, i) => <p key={id}><Link href={`/tasks/${id}`}>Открыть задание{issued.length > 1 ? ` ${i + 1}` : ""}</Link></p>)}</div> : null}
        </section>
      </aside>
    </div> : null}
    {tab === "Предпросмотр" ? <div className={styles.work}>
      <HomeworkSheet key={file?.name ?? effectiveFile?.id ?? "none"} document={doc} file={effectiveFile} local={file}
        url={effectiveFile && fileHomeworkApi.templateFile(templateID, effectiveFile.id)} />
      <section className={`panel ${styles.stack}`}><h2>{doc.title || "Работа из файла"}</h2>
        {doc.note ? <p className={`notice ${styles.note}`}>{doc.note}</p> : null}
        {doc.questions.map((q, i) => <label key={q.id}>№{doc.first + i} · {kinds[q.type]}
          {q.type === "long_text" ? <textarea readOnly placeholder="Решение" /> : <input readOnly placeholder="Ответ" />}
        </label>)}
      </section>
    </div> : null}
    {autosave.error ? <div className={styles.inline}><p className="field-error" role="alert">Изменения не сохранены. {autosave.error}</p>
      <button type="button" className="secondary" onClick={() => void autosave.flush()}>Повторить сохранение</button></div> : null}
    <div className={styles.inline}><span className="muted" role="status">{autosave.saving ? "Сохраняем…" : dirty ? "Есть несохранённые изменения" : template ? `Сохранено · Версия ${template.revision}` : "Новый черновик"}</span>
      {template && template.revision > 1 && !history ? <button type="button" className="secondary" onClick={() => void showVersion(template.revision - 1)}>История версий</button> : null}
    </div>
    {history ? <section className={`panel ${styles.stack}`}><h2>Версия {history.revision} · {history.document.title || "Без названия"}</h2>
      {history.file ? <a href={fileHomeworkApi.templateFile(history.id, history.file.id)}>Скачать лист этой версии</a> : null}
      <ol start={history.document.first}>{history.document.questions.map(q => <li key={q.id}>{kinds[q.type]} · {q.prompt || "Из файла"}{q.key ? ` · ${q.key}` : ""}</li>)}</ol>
      <div className={styles.inline}>
        <button type="button" className="secondary" disabled={history.revision === 1} onClick={() => void showVersion(history.revision - 1)}>Предыдущая</button>
        <button type="button" className="secondary" disabled={history.revision === template?.revision} onClick={() => void showVersion(history.revision + 1)}>Следующая</button>
        <button type="button" className="secondary" onClick={() => setHistory(undefined)}>Закрыть историю</button>
      </div>
    </section> : null}
  </section>;
}
