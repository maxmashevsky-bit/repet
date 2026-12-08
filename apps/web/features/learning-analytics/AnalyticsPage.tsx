"use client";
import { Select } from "../ui/Select";

import Link from "next/link";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { analyticsApi, type AnalyticsExam, type AnalyticsQuery, type AnalyticsReport, type AnalyticsRecommendation, type AnalyticsStudent, type AnalyticsTopic } from "../../shared/api/analytics";
import type { CatalogPage } from "../../shared/api/catalog";
import { ApiError } from "../../shared/api/client";
import { useWorkspace } from "../app-shell/AppShell";
import { TaskSectionNav } from "../tasks/TaskSectionNav";
import { Icon } from "../ui/Icon";
import { analyticsRange, metricSample, parseAnalyticsExams, parseAnalyticsReport, parseAnalyticsTopics, percentage } from "./model";

function AnalyticsError({ error, retry }: { error: unknown; retry?: () => void }) {
  const message = error instanceof ApiError && error.status === 404 ? "Результаты недоступны. Проверьте связь с учеником." : error instanceof ApiError && error.status === 400 ? "Проверьте даты: доступен период до 366 дней." : error instanceof Error ? error.message : "Не удалось загрузить успеваемость.";
  return <div className="material-error" role="alert"><p>{message}</p>{retry ? <button type="button" className="secondary" onClick={retry}><Icon name="arrow" size={16} />Повторить</button> : null}</div>;
}
export function AnalyticsPage() {
  const { dashboard } = useWorkspace(), tutor = dashboard.user.role === "tutor";
  const [selected, setSelected] = useState("");
  if (!tutor && dashboard.user.role !== "student") return <p>Раздел недоступен для этой роли.</p>;
  const studentID = tutor ? selected : dashboard.user.id;
  return <section className="analytics-page"><TaskSectionNav /><header className="material-page-heading"><div><p className="material-kicker">Учебные результаты</p><h1>{tutor ? "Успеваемость учеников" : "Мой прогресс"}</h1></div><Icon name="chart" size={32} /></header>{tutor ? <StudentPicker value={selected} change={setSelected} /> : null}{studentID ? <AnalyticsWorkspace key={studentID} studentID={studentID} tutor={tutor} /> : null}</section>;
}
export function StudentPicker({ value, change }: { value: string; change: (v: string) => void }) {
  const [offset, setOffset] = useState(0), [retry, setRetry] = useState(0), [data, setData] = useState<{ key: string; page?: CatalogPage<AnalyticsStudent>; error?: unknown }>({ key: "" });
  const key = `${offset}:${retry}`;
  useEffect(() => { const c = new AbortController(); analyticsApi.students(offset, c.signal).then(page => { if (!c.signal.aborted) setData({ key, page }); }).catch((error: unknown) => { if (!c.signal.aborted) setData({ key, error }); }); return () => c.abort(); }, [key, offset]);
  return <div className="analytics-students">{data.key !== key ? <p role="status">Загружаем учеников…</p> : data.error ? <AnalyticsError error={data.error} retry={() => setRetry(n => n + 1)} /> : data.page?.items.length ? <><label>Ученик<Select value={value} onChange={e => change(e.target.value)}><option value="">Выберите ученика</option>{data.page.items.map(s => <option key={s.id} value={s.id}>{s.display_name}</option>)}</Select></label><Pager page={data.page} label="Страницы учеников" change={n => { change(""); setOffset(n); }} /></> : <p className="muted">Пока нет учеников с подтверждённой связью.</p>}</div>;
}
function AnalyticsWorkspace({ studentID, tutor }: { studentID: string; tutor: boolean }) {
  const [query, setQuery] = useState<AnalyticsQuery>(() => analyticsRange(30)), [retry, setRetry] = useState(0);
  const [state, setState] = useState<{ key: string; report?: AnalyticsReport; error?: unknown }>({ key: "" });
  const key = JSON.stringify([studentID, query, retry]);
  useEffect(() => { const c = new AbortController(); analyticsApi.report(studentID, query, c.signal).then(parseAnalyticsReport).then(report => { if (report.student.id !== studentID) throw new Error("Некорректный ученик в отчёте."); if (!c.signal.aborted) setState({ key, report }); }).catch((error: unknown) => { if (!c.signal.aborted) setState({ key, error }); }); return () => c.abort(); }, [studentID, query, key]);
  function applyPeriod(next: AnalyticsQuery) {
    setQuery(next);
    setRetry(n => n + 1);
  }
  function period(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    applyPeriod({ from: String(form.get("from")), to: String(form.get("to")), topic_offset: 0, exam_offset: 0 });
  }
  const report = state.report;

  function onAccessError(error: unknown) { setState({ key, error }); }

  return <>
    <form className="analytics-filters" onSubmit={period}><label>Период<Select aria-label="Быстрый период" defaultValue="30" onChange={e => applyPeriod(analyticsRange(Number(e.target.value)))}><option value="30">30 дней</option><option value="90">90 дней</option><option value="365">Год</option></Select></label><label>С<input key={`from:${query.from}`} name="from" type="date" defaultValue={query.from} required /></label><label>По<input key={`to:${query.to}`} name="to" type="date" defaultValue={query.to} required /></label><button type="submit" className="secondary"><Icon name="calendar" size={17} />Показать</button></form>
    {state.key !== key ? <p role="status" aria-busy="true">Загружаем успеваемость…</p>
      : state.error ? <AnalyticsError error={state.error} retry={() => setRetry(n => n + 1)} />
      : report ? <>
        <h2 className="analytics-student-name">{report.student.display_name}</h2>
        <Summary report={report} />
        <section className="analytics-section"><h2>Динамика решений</h2><DailyChart report={report} /></section>
        <section className="analytics-section">
          <h2>Темы и освоение</h2>
          <AnalyticsPages initialPage={report.topics} label="Страницы тем" empty="За этот период ещё нет ответов."
            load={(offset, signal) => analyticsApi.page(studentID, query, "topics", offset, signal).then(parseAnalyticsTopics)}
            onAccessError={onAccessError} renderItems={items => <TopicCards items={items} />} />
        </section>
        <Recommendations report={report} tutor={tutor} />
        <section className="analytics-section">
          <h2>История пробников</h2>
          <AnalyticsPages initialPage={report.exams} label="Страницы пробников" empty="За этот период пробников нет."
            load={(offset, signal) => analyticsApi.page(studentID, query, "exams", offset, signal).then(parseAnalyticsExams)}
            onAccessError={onAccessError} renderItems={items => <ExamCards items={items} tutor={tutor} />} />
        </section>
        <p className="analytics-updated muted">Обновлено {new Date(report.generated_at).toLocaleString("ru-RU", { timeZone: "UTC" })} UTC</p>
      </> : null}
  </>;
}

function AnalyticsPages<T>({ initialPage, label, empty, load, onAccessError, renderItems }: {
  initialPage: CatalogPage<T>;
  label: string;
  empty: string;
  load: (offset: number, signal: AbortSignal) => Promise<CatalogPage<T>>;
  onAccessError: (error: unknown) => void;
  renderItems: (items: T[]) => ReactNode;
}) {
  const [page, setPage] = useState(initialPage);
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState<{ offset: number; error: unknown }>();
  const request = useRef<AbortController>(null);

  useEffect(() => () => request.current?.abort(), []);

  async function change(offset: number) {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setFailure(undefined);
    try {
      const next = await load(offset, controller.signal);
      if (next.offset !== offset) throw new Error("Не удалось проверить страницу отчёта.");
      if (!controller.signal.aborted) setPage(next);
    } catch (error) {
      if (controller.signal.aborted) return;
      if (error instanceof ApiError && [401, 403, 404].includes(error.status)) onAccessError(error);
      else setFailure({ offset, error });
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setLoading(false);
    }
  }

  return <div aria-busy={loading}>
    {page.items.length ? renderItems(page.items) : <p className="muted">{empty}</p>}
    <Pager page={page} label={label} change={change} disabled={loading} />
    {loading ? <p role="status">Загружаем страницу…</p> : null}
    {failure ? <AnalyticsError error={failure.error} retry={() => void change(failure.offset)} /> : null}
  </div>;
}

function TopicCards({ items }: { items: AnalyticsTopic[] }) {
  return <div className="analytics-topics">{items.map(t => <article className="analytics-topic" key={t.key}><div><h3>{t.topic}</h3>{t.subtopic ? <p>{t.subtopic}</p> : null}<span className={`analytics-level level-${t.level}`}>{{ insufficient: "Мало данных", practice: "Нужно повторить", developing: "Закрепляем", secure: "Уверенный результат" }[t.level]}</span></div><div className="analytics-topic-score"><strong>{percentage(t.accuracy)}</strong>{t.accuracy !== null && <progress max={100} value={t.accuracy} aria-label={`Верные ответы: ${t.topic}`} />}<span>{metricSample(t)}</span></div><dl><div><dt>Отправок</dt><dd>{t.attempts}</dd></div><div><dt>Ошибок</dt><dd>{t.mistakes}</dd></div><div><dt>На проверке</dt><dd>{t.pending}</dd></div><div><dt>С подсказкой</dt><dd>{t.hinted}</dd></div></dl><p className="analytics-topic-change">{t.change === null ? "Недостаточно оценок для сравнения" : `${t.change > 0 ? "+" : ""}${t.change.toLocaleString("ru-RU")} п. п.`}<span>{t.previous_graded} / {t.recent_graded} оценённых попыток по половинам периода</span></p></article>)}</div>;
}

function ExamCards({ items, tutor }: { items: AnalyticsExam[]; tutor: boolean }) {
  return <div className="analytics-exams">{items.map(exam => <article key={exam.id}><div><h3>{exam.title}</h3><p>{new Date(exam.started_at).toLocaleDateString("ru-RU", { timeZone: "UTC" })}</p></div><div><strong>{exam.completed_at ? `${exam.points} / ${exam.max_points}` : "В процессе"}</strong>{exam.pending ? <span>На проверке: {exam.pending}</span> : null}{!tutor ? <Link href={`/tasks/study/${exam.id}`}>{exam.completed_at ? "Результат" : "Продолжить"}<Icon name="arrow" size={16} /></Link> : null}</div></article>)}</div>;
}

function Summary({ report: r }: { report: AnalyticsReport }) {
  return <><dl className="analytics-summary"><div><dt>Верно среди оценённых</dt><dd>{percentage(r.summary.accuracy)}</dd><dd className="metric-detail">{metricSample(r.summary)}</dd></div><div><dt>Отправлено ответов</dt><dd>{r.summary.attempts}</dd><dd className="metric-detail">Ошибочных попыток: {r.summary.mistakes}</dd></div><div><dt>Ожидают проверки</dt><dd>{r.summary.pending}</dd><dd className="metric-detail">Не включены в процент верных</dd></div><div><dt>Ответы с подсказкой</dt><dd>{percentage(r.summary.hint_rate)}</dd><dd className="metric-detail">Раскрыто подсказок: {r.summary.hints}</dd></div></dl><div className="analytics-homework"><h2>Домашние задания</h2><dl><div><dt>Всего назначено</dt><dd>{r.homework.total}</dd></div><div><dt>Выполнено</dt><dd>{r.homework.done}</dd></div><div><dt>Сдано на проверку</dt><dd>{r.homework.submitted}</dd></div><div><dt>Просрочено</dt><dd>{r.homework.overdue}</dd></div></dl></div></>;
}
export function DailyChart({ report }: { report: Pick<AnalyticsReport,"timeline"> }) {
  if (!report.timeline.length) return <p className="muted">График появится после первых решений.</p>;
  if (!report.timeline.some(day => day.graded > 0)) return <p className="muted">За этот период проверенных ответов пока нет.</p>
  return <><div className="analytics-chart-wrap"><div className="analytics-chart-scale" aria-hidden="true"><span>100%</span><span>50%</span><span>0%</span></div><div className="analytics-chart" role="img" aria-label="Доля верных среди оценённых отправок по дням"><div className="analytics-chart-bars">{report.timeline.map(day => <div className="analytics-chart-day" key={day.day} title={`${day.day}: ${percentage(day.accuracy)}, ${day.graded} оценённых попыток`}><div><span style={{ height: `${day.accuracy ?? 0}%` }} /></div><time dateTime={day.day}>{day.day.slice(8)}.{day.day.slice(5, 7)}</time></div>)}</div></div></div><details className="analytics-chart-data"><summary>Данные по дням</summary><div className="analytics-table-scroll"><table><thead><tr><th>Дата, UTC</th><th>Отправок</th><th>Оценено</th><th>Верно</th><th>Доля верных</th></tr></thead><tbody>{report.timeline.map(d => <tr key={d.day}><th>{d.day}</th><td>{d.attempts}</td><td>{d.graded}</td><td>{d.correct}</td><td>{percentage(d.accuracy)}</td></tr>)}</tbody></table></div></details></>;
}
function Recommendations({ report, tutor }: { report: AnalyticsReport; tutor: boolean }) {
  const [selected, setSelected] = useState<AnalyticsRecommendation>();
  return <section className="analytics-section"><h2>{tutor ? "Что стоит повторить" : "Следующая тренировка"}</h2>{!report.recommendations.length ? <p className="muted">По оценённым ответам нет ошибок для повторения.</p> : <div className="analytics-recommendations">{report.recommendations.map(r => <article key={r.topic_key}><div><h3>{r.topic}{r.subtopic ? ` · ${r.subtopic}` : ""}</h3><p>{r.errors} ошибок из {r.sample} оценённых ответов.{r.reason === "few_observations" ? " Пока мало данных для вывода об освоении." : r.reason === "weak_topic" ? " Тему стоит повторить." : " Полезно разобрать отдельные ошибки."}</p>{r.exercises.length?<details className="analytics-error-list"><summary>Ошибки в последней работе</summary><ol>{r.exercises.map(e=><li key={e.exercise_id}><p>{e.prompt}</p><span>Попыток: {e.attempts} · ошибочных: {e.mistakes}</span></li>)}</ol></details>:null}</div>{tutor ? <button className="secondary" type="button" onClick={() => setSelected(r)}><Icon name="task" size={17} />Назначить повторение</button> : <Link className="button secondary" href={r.href}>Работа над ошибками<Icon name="arrow" size={17} /></Link>}</article>)}</div>}{selected ? <RepeatForm key={`${selected.run_id}:${selected.topic_key}`} studentID={report.student.id} recommendation={selected} close={() => setSelected(undefined)} /> : null}</section>;
}
function RepeatForm({ studentID, recommendation: r, close }: { studentID: string; recommendation: AnalyticsRecommendation; close: () => void }) {
  const [busy, setBusy] = useState(false), [error, setError] = useState<unknown>(), [created, setCreated] = useState("");
  const pending = useRef<{ payload: string; nonce: string } | undefined>(undefined), gate = useRef(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); if (gate.current) return; gate.current = true; setBusy(true); setError(undefined);
    try { const due = new Date(String(new FormData(e.currentTarget).get("due"))); const body = { run_id: r.run_id, topic_key: r.topic_key, due_at: due.toISOString() }, payload = JSON.stringify(body); if (pending.current?.payload !== payload) pending.current = { payload, nonce: crypto.randomUUID() }; const result = await analyticsApi.repeat(studentID, { ...body, request_id: pending.current.nonce }); setCreated(result.id); }
    catch (e) { setError(e); } finally { gate.current = false; setBusy(false); }
  }
  return <form className="analytics-repeat" onSubmit={submit}><header><h3>Повторение: {r.topic}</h3><button type="button" className="icon-button" aria-label="Закрыть повторение" title="Закрыть" onClick={close} disabled={busy}><Icon name="close" size={18} /></button></header>{created ? <p role="status">Повторение назначено. <Link href={`/tasks/${created}`}>Открыть задание</Link></p> : <><label>Срок сдачи<input name="due" type="datetime-local" required disabled={busy} /></label>{error ? <AnalyticsError error={error} /> : null}<button type="submit" disabled={busy}><Icon name="send" size={17} />{busy ? "Назначаем…" : "Назначить"}</button></>}</form>;
}
function Pager({ page, label, change, disabled = false }: { page: { offset: number; limit: number; total: number }; label: string; change: (offset: number) => void; disabled?: boolean }) {
  return page.total > page.limit || page.offset ? <nav className="material-pagination" aria-label={label}><button type="button" className="secondary" disabled={disabled || !page.offset} onClick={() => change(Math.max(0, page.offset - page.limit))}><Icon name="arrow" className="back" size={16} />Назад</button><span>{Math.floor(page.offset / page.limit) + 1} / {Math.max(1, Math.ceil(page.total / page.limit))}</span><button type="button" className="secondary" disabled={disabled || page.offset + page.limit >= page.total} onClick={() => change(page.offset + page.limit)}>Далее<Icon name="arrow" size={16} /></button></nav> : null;
}
