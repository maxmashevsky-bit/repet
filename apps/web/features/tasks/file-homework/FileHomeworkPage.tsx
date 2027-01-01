"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { fileHomeworkApi, type FileHomework, type HomeworkAttempt, type HomeworkDraft, type HomeworkMark, type HomeworkReport } from "../../../shared/api/file-homework";
import { formatDateTime } from "../../../shared/lib/date";
import { useWorkspace } from "../../app-shell/AppShell";
import { Select } from "../../ui/Select";
import { HomeworkSheet } from "./HomeworkSheet";
import { useHomeworkAutosave } from "./useHomeworkAutosave";
import styles from "./Homework.module.css";

const errorText = (reason: unknown) => reason instanceof Error ? reason.message : "Не удалось выполнить действие.";
const label: Record<HomeworkMark["status"], string> = {
  "": "Без отметки", correct: "Верно", partial: "Частично верно", wrong: "Ошибка", redo: "Переделать", discuss: "Разберём на уроке",
};
const statusLabel: Record<FileHomework["status"], string> = {
  assigned: "Назначено", overdue: "Просрочено", submitted: "На проверке", revision: "На исправлении", done: "Завершено",
};
const maxFiles = 5;

function writtenQuestions(work: FileHomework, attempt: number) {
  const prior = attempt <= 1 ? undefined : work.history.find(item => item.number === attempt - 1)?.report;
  return work.document.questions.flatMap((q, i) => q.type === "long_text" &&
    (attempt <= 1 || prior?.marks[q.id]?.status === "redo") ? [{ ...q, number: work.document.first + i }] : []);
}

export function FileHomeworkPage({ assignmentID, attempt, embedded, onChanged }: { assignmentID: string; attempt?: number; embedded?: boolean; onChanged?: () => void }) {
  const { dashboard } = useWorkspace();
  const search = useSearchParams();
  const [data, setData] = useState<FileHomework>();
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void fileHomeworkApi.assignment(assignmentID, controller.signal).then(result => {
      if (!controller.signal.aborted) { setData(result); setError(""); }
    }).catch(reason => { if (!controller.signal.aborted) setError(errorText(reason)); });
    return () => controller.abort();
  }, [assignmentID, dashboard.user.id, retry]);
  if (error) return <div className={styles.stack}><p role="alert">{error}</p><button className="secondary" type="button" onClick={() => { setError(""); setRetry(n => n + 1); }}>Повторить</button></div>;
  if (data?.id !== assignmentID) return <p role="status">Загружаем задание…</p>;
  const requested = attempt ?? (embedded ? 0 : Number(search.get("attempt")));
  return <HomeworkWork key={`${dashboard.user.id}:${data.id}:${data.attempt}:${data.status}`}
    work={data} teacher={dashboard.user.role === "tutor"} requested={requested} embedded={embedded} change={value => { setData(value); onChanged?.(); }} />;
}

function HomeworkWork({ work, teacher, requested, change, embedded }: {
  work: FileHomework; teacher: boolean; requested: number; embedded?: boolean; change: (work: FileHomework) => void;
}) {
  const { dashboard } = useWorkspace();
  const [mobile, setMobile] = useState("Ответы");
  const [selected, setSelected] = useState(0);
  const current = work.history.find(item => item.number === (selected || requested)) ?? work.history.at(-1);
  const test = work.history[0]?.test;
  const draftEditable = !teacher && Boolean(work.draft);
  const written = writtenQuestions(work, current?.number ?? 1);
  const totalTest = work.document.questions.length - writtenQuestions(work, 1).length;
  return <section className={styles.page}>
    <div className={styles.heading}>
      <div>
        {!embedded && <Link className="inline-link" href="/tasks">← К заданиям</Link>}
        <h1>{work.document.title}</h1>
        <p className="muted">Сдать до {formatDateTime(work.due_at, dashboard.user.timezone)} · {statusLabel[work.status]}</p>
      </div>
    </div>
    <div className={`tabs ${styles.mobileTabs}`} aria-label="Вариант и ответы">
      {["Вариант", teacher ? "Проверка" : "Ответы"].map((item, index) =>
        <button type="button" key={item} className={mobile === (index === 0 ? "Вариант" : "Ответы") ? "active" : ""}
          aria-pressed={mobile === (index === 0 ? "Вариант" : "Ответы")} onClick={() => setMobile(index === 0 ? "Вариант" : "Ответы")}>{item}</button>)}
    </div>
    <div className={styles.work}>
      <div className={mobile !== "Вариант" ? styles.mobileHidden : ""}>
        <HomeworkSheet document={work.document} file={work.condition} url={work.condition && fileHomeworkApi.file(work.id, work.condition.id)} />
      </div>
      <div className={`${styles.stack} ${mobile === "Вариант" ? styles.mobileHidden : ""}`}>
        {work.document.note ? <p className={`notice ${styles.note}`}>{work.document.note}</p> : null}
        {test ? <section className={`panel ${styles.stack}`}>
          <h2>Тестовая часть</h2>
          <div className={styles.quizScore}>{test.correct}/{test.total} · {Math.round(100 * test.correct / test.total)}%</div>
          <ul className={styles.list}>{test.items.map(item => <li className={styles.row} key={item.id}>
            <span><strong>№{item.number}</strong> · {item.status === "correct" ? "Верно" : item.status === "blank" ? "Пропущено" : "Ошибка"}</span>
            <span>Ответ: {item.answer || "—"}</span><span>Ключ: {item.key}</span>
          </li>)}</ul>
        </section> : null}
        {work.status === "submitted" && !teacher ? <p className="notice" role="status">Решения отправлены. Преподаватель пришлёт отчёт после проверки.</p> : null}
        {work.history.length > 1 ? <label>История сдач<Select value={current?.number ?? ""} onChange={e => setSelected(Number(e.target.value))}>
          {work.history.map(item => <option value={item.number} key={item.number}>Сдача {item.number} · {formatDateTime(item.submitted_at, dashboard.user.timezone)}</option>)}
        </Select></label> : null}
        {current && (written.length > 0 || current.submission.discuss?.length) ? <section className={`panel ${styles.stack}`}>
          <h2>{current.number === 1 ? "Отправленные решения" : `Исправление · сдача ${current.number}`}</h2>
          <Submission assignmentID={work.id} draft={current.submission} work={work} attempt={current.number} />
          {current.report ? <ReportPreview work={work} report={current.report} heading="Отчёт преподавателя" /> : null}
        </section> : null}
        {teacher && work.status === "submitted" && current?.number === work.attempt ? <ReportEditor key={current.number} work={work} attempt={current} change={change} /> : null}
        {draftEditable ? <StudentAnswers work={work} change={change} /> : null}
        {teacher && !current ? <section className="panel"><h2>Ожидаем сдачу</h2><p>{totalTest} тестовых · {work.document.questions.length - totalTest} письменных</p></section> : null}
      </div>
    </div>
  </section>;
}

function Submission({ assignmentID, draft, work, attempt }: { assignmentID: string; draft: HomeworkDraft; work: FileHomework; attempt: number }) {
  const written = writtenQuestions(work, attempt);
  return <div className={styles.stack}>
    {written.map(q => draft.written?.[q.id] ? <p className={styles.note} key={q.id}><strong>№{q.number}.</strong> {draft.written[q.id]}</p> : null)}
    {draft.comment ? <p className={styles.note}>{draft.comment}</p> : null}
    {draft.discuss?.length ? <p>Разобрать на уроке · {work.document.questions.flatMap((q, i) => draft.discuss?.includes(q.id) ? [`№${work.document.first + i}`] : []).join(", ")}</p> : null}
    {draft.files?.map(file => <a className="button secondary" href={fileHomeworkApi.file(assignmentID, file.id)} key={file.id}>{file.name}</a>)}
  </div>;
}

function StudentAnswers({ work, change }: { work: FileHomework; change: (work: FileHomework) => void }) {
  const { refresh } = useWorkspace();
  const [draft, setDraft] = useState<HomeworkDraft>(work.draft ?? {});
  const [pendingFiles, setPending] = useState<File[]>([]);
  const [edit, setEdit] = useState(0);
  const [saved, setSaved] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const revision = useRef(work.revision);
  const request = useRef<string | undefined>(undefined);
  const test = work.attempt === 0 ? work.document.questions.flatMap((q, i) => q.type !== "long_text" ? [{ ...q, number: work.document.first + i }] : []) : [];
  const written = writtenQuestions(work, work.attempt + 1);
  const dirty = edit !== saved;
  const save = useCallback(async () => {
    const out = await fileHomeworkApi.save(work.id, revision.current, work.attempt, draft, pendingFiles);
    revision.current = out.revision;
    setDraft(current => ({ ...current, files: out.draft.files }));
    setPending([]);
    setSaved(edit);
  }, [draft, edit, pendingFiles, work.attempt, work.id]);
  const autosave = useHomeworkAutosave(dirty, !busy, save, edit);
  const files = draft.files ?? [];
  const fileControlsDisabled = autosave.saving || busy;
  const entered = test.filter(q => draft.answers?.[q.id]?.trim()).length;

  function update(patch: Partial<HomeworkDraft>) {
    setDraft(current => ({ ...current, ...patch }));
    setEdit(value => value + 1);
    setError("");
  }
  function toggleDiscuss(id: string) {
    const current = draft.discuss ?? [];
    update({ discuss: current.includes(id) ? current.filter(entry => entry !== id) : [...current, id] });
  }
  function attach(selected: File[]) {
    if (files.length + pendingFiles.length + selected.length > maxFiles ||
      selected.some(file => !/\.(pdf|png|jpe?g)$/i.test(file.name)) ||
      [...pendingFiles, ...selected].reduce((sum, file) => sum + file.size, 0) > 5 * 1024 * 1024) {
      setError("Прикрепите до пяти PDF, PNG или JPEG общим размером до 5 МБ."); return;
    }
    setPending(old => [...old, ...selected]); setEdit(value => value + 1); setError("");
  }
  async function submit() {
    if (fileControlsDisabled) return;
    if (written.length && !files.length && !pendingFiles.length && !draft.comment?.trim() &&
      !written.some(q => draft.written?.[q.id]?.trim())) {
      setError("Добавьте письменное решение: текст, фото или PDF."); return;
    }
    const empty = test.length - entered;
    if (test.length && !window.confirm(`${empty ? `Осталось без ответа: ${empty}. ` : ""}После сдачи откроются правильные ответы теста. Сдать работу?`)) return;
    setBusy(true); setError("");
    try {
      if (!await autosave.flush()) return;
      request.current ??= crypto.randomUUID();
      const out = await fileHomeworkApi.submit(work.id, revision.current, work.attempt, request.current);
      change(out); await refresh("notifications");
    } catch (reason) { setError(errorText(reason)); } finally { setBusy(false); }
  }
  return <div className={styles.stack}>
    {test.length ? <section className={`panel ${styles.stack}`}>
      <div className={`${styles.inline} ${styles.spread}`}><h2>Тестовая часть</h2><strong>{entered} из {test.length}</strong></div>
      <div className={styles.answerGrid}>{test.map(q => <div className={styles.stack} key={q.id}>
        <label className={styles.answer}>№{q.number}<input aria-label={`Ответ №${q.number}`} maxLength={250}
          value={draft.answers?.[q.id] ?? ""} placeholder={q.type === "numeric" ? "Число" : "Ответ"} disabled={busy}
          onChange={e => update({ answers: { ...draft.answers, [q.id]: e.target.value } })} /></label>
        <label className={styles.checkbox}><input type="checkbox" checked={draft.discuss?.includes(q.id) ?? false} disabled={busy}
          onChange={() => toggleDiscuss(q.id)} /> Разобрать</label>
      </div>)}</div>
    </section> : null}
    {written.length ? <section className={`panel ${styles.stack}`}>
      <h2>{work.attempt ? "Исправление" : "Развёрнутые ответы"}</h2>
      <p className="muted">{written.map(q => `№${q.number}`).join(", ")} · Проверяет преподаватель</p>
      {files.map((file, i) => <div className={styles.row} key={file.id}>
        <a href={fileHomeworkApi.file(work.id, file.id)}>{file.name}</a>
        <button type="button" className="secondary" aria-label={`Поднять ${file.name}`} disabled={fileControlsDisabled || i === 0} onClick={() => {
          const order = [...files]; [order[i - 1], order[i]] = [order[i], order[i - 1]]; update({ files: order });
        }}>↑</button>
        <button type="button" className="secondary" disabled={fileControlsDisabled} onClick={() => update({ files: files.filter(item => item.id !== file.id) })}>Удалить</button>
      </div>)}
      {pendingFiles.map((file, i) => <div className={styles.row} key={`${file.name}:${i}`}>
        <span>{file.name} · ожидает сохранения</span>
        <button type="button" className="secondary" disabled={fileControlsDisabled} onClick={() => { setPending(old => old.filter((_, n) => n !== i)); setEdit(n => n + 1); }}>Убрать</button>
      </div>)}
      <label>Прикрепить фото или PDF<input type="file" multiple accept=".pdf,.png,.jpg,.jpeg" disabled={fileControlsDisabled}
        onChange={e => { attach(Array.from(e.target.files ?? [])); e.target.value = ""; }} /></label>
      <label className={styles.camera}>Сфотографировать решение<input type="file" accept="image/jpeg,image/png" capture="environment" disabled={fileControlsDisabled}
        onChange={e => { if (e.target.files?.length) attach(Array.from(e.target.files)); e.target.value = ""; }} /></label>
      <label>Общее решение или комментарий<textarea rows={3} value={draft.comment ?? ""} maxLength={3000} disabled={busy}
        onChange={e => update({ comment: e.target.value })} /></label>
      <details><summary>Написать решение к отдельному номеру</summary>
        <div className={styles.stack}>{written.map(q => <div className={styles.stack} key={q.id}>
          <label>Решение №{q.number}<textarea rows={2} maxLength={3000} disabled={busy} value={draft.written?.[q.id] ?? ""}
            onChange={e => update({ written: { ...draft.written, [q.id]: e.target.value } })} /></label>
          <label className={styles.checkbox}><input type="checkbox" disabled={busy} checked={draft.discuss?.includes(q.id) ?? false}
            onChange={() => toggleDiscuss(q.id)} /> Разобрать №{q.number} на уроке</label>
        </div>)}</div>
      </details>
    </section> : null}
    {error ? <p className="field-error" role="alert">{error}</p> : null}
    {autosave.error ? <div className={styles.inline}><p className="field-error" role="alert">Черновик не сохранён. {autosave.error}</p>
      <button type="button" className="secondary" onClick={() => void autosave.flush()}>Повторить сохранение</button></div> : null}
    <p className="muted" role="status">{autosave.saving ? "Сохраняем черновик…" : dirty ? "Есть несохранённые ответы" : saved || work.revision ? "Черновик сохранён" : ""}</p>
    <button type="button" disabled={fileControlsDisabled} onClick={() => void submit()}>
      {busy ? "Отправляем…" : work.attempt ? "Отправить исправление" : !test.length ? "Отправить преподавателю" : written.length ? "Сдать работу" : "Сдать тест"}
    </button>
  </div>;
}

function ReportPreview({ work, report, heading }: { work: FileHomework; report: HomeworkReport; heading: string }) {
  return <div className={styles.stack}>
    <h3>{heading}</h3>
    {report.text ? <p className={styles.note}>{report.text}</p> : null}
    <ul className={styles.list}>{work.document.questions.flatMap((q, i) => {
      const mark = report.marks[q.id];
      return mark ? [<li className={styles.row} key={q.id}><p>
        <strong>№{work.document.first + i}{mark.status ? ` · ${label[mark.status]}` : ""}</strong>
        {mark.score !== undefined ? ` · Баллы: ${mark.score}` : ""}{mark.comment ? `\n${mark.comment}` : ""}
      </p></li>] : [];
    })}</ul>
  </div>;
}

function ReportEditor({ work, attempt, change }: { work: FileHomework; attempt: HomeworkAttempt; change: (data: FileHomework) => void }) {
  const { refresh } = useWorkspace();
  const [report, setReport] = useState<HomeworkReport>(attempt.report_draft ?? { text: "", marks: {} });
  const [preview, setPreview] = useState(false);
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const numbers = writtenQuestions(work, attempt.number);
  function mark(id: string, patch: Partial<HomeworkMark>) {
    const marks = { ...report.marks, [id]: { ...{ status: "", comment: "" } as HomeworkMark, ...report.marks[id], ...patch } };
    if (!marks[id].status && !marks[id].comment.trim() && marks[id].score === undefined) delete marks[id];
    setReport({ ...report, marks }); setSaved(false);
  }
  async function save(publish: boolean) {
    if (busy) return;
    if (publish && !report.text.trim() && !Object.keys(report.marks).length) {
      setError("Напишите отчёт или оставьте отметку по номеру."); return;
    }
    setBusy(true); setError("");
    try {
      change(await fileHomeworkApi.report(work.id, attempt.number, attempt.report_revision ?? 0, report, publish));
      if (publish) await refresh("notifications");
      else setSaved(true);
    } catch (reason) { setError(errorText(reason)); } finally { setBusy(false); }
  }
  return <section className={`panel ${styles.stack}`}>
    <h2>Ручная проверка</h2>
    <label>Мой отчёт<textarea value={report.text} maxLength={8000} rows={5} disabled={busy}
      onChange={e => { setReport({ ...report, text: e.target.value }); setSaved(false); }} /></label>
    <details><summary>Отметки по номерам и баллы</summary>
      <div className={styles.stack}>{numbers.map(q => <fieldset className={styles.checks} key={q.id}>
        <legend>№{q.number}</legend>
        <div className={styles.split}>
          <label>Отметка №{q.number}<Select aria-label={`Отметка №${q.number}`} value={report.marks[q.id]?.status ?? ""} disabled={busy}
            onChange={e => mark(q.id, { status: e.target.value as HomeworkMark["status"] })}>
            {Object.entries(label).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
          </Select></label>
          <label>Баллы №{q.number}<input type="number" min={0} max={1000} value={report.marks[q.id]?.score ?? ""} disabled={busy}
            onChange={e => mark(q.id, { score: e.target.value === "" ? undefined : Number(e.target.value) })} /></label>
        </div>
        <label>Пояснение №{q.number}<textarea rows={2} value={report.marks[q.id]?.comment ?? ""} maxLength={2000}
          disabled={busy} onChange={e => mark(q.id, { comment: e.target.value })} /></label>
      </fieldset>)}</div>
    </details>
    {preview ? <ReportPreview work={work} report={report} heading="Предпросмотр отчёта" /> : null}
    {saved ? <p role="status" className="muted">Черновик отчёта сохранён.</p> : null}
    {error ? <p role="alert" className="field-error">{error}</p> : null}
    <div className={styles.inline}>
      <button type="button" className="secondary" disabled={busy} onClick={() => void save(false)}>Сохранить черновик</button>
      <button type="button" className="secondary" onClick={() => setPreview(open => !open)}>{preview ? "Скрыть предпросмотр" : "Предпросмотр отчёта"}</button>
      <button type="button" disabled={busy} onClick={() => void save(true)}>Отправить отчёт</button>
    </div>
  </section>;
}
