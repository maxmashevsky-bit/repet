"use client";
import { Select } from "../ui/Select";


import { FormEvent, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { ApiError, productApi } from "../../shared/api/client";
import type { Assignment } from "../../shared/api/types";
import { formatDateTime } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { BrandMark } from "../ui/Brand";
import { Icon } from "../ui/Icon";
import { TaskSectionNav } from "./TaskSectionNav";
import { MaterialAssignmentComposer } from "./MaterialAssignmentComposer";
import {AssignmentPage} from "../html-lessons/HTMLAssignmentPage";
import { useAssignmentPage } from "./useAssignmentPage";
import { useAssignmentAnswer } from "./use-assignment-answer";

const assignmentLabels: Record<Assignment["status"],string> = {draft:"Черновик",assigned:"Назначено",submitted:"На проверке",revision:"На доработке",done:"Проверено",overdue:"Просрочено",archived:"В архиве"};
const studentFilters: Record<string, string> = { "Нужно сделать": "open", "На проверке": "submitted", "Проверено": "done", "Все": "" };
const teacherFilters: Record<string, string> = { "Все": "", "Назначенные": "assigned", "На проверку": "submitted", "Проверено": "done" };

function AssignmentPaging({ page }: { page: ReturnType<typeof useAssignmentPage> }) {
  return <>
    {page.loading ? <p className="muted" role="status">Загружаем задания…</p> : null}
    {page.error ? <div className="actions"><p className="field-error" role="alert">{page.error}</p><button type="button" className="secondary" onClick={page.reload}>Повторить</button></div> : null}
    {page.hasPrevious || page.hasNext ? <div className="actions" aria-label="Страницы заданий">
      <button type="button" className="secondary" disabled={!page.hasPrevious || page.loading} onClick={page.previous}>Предыдущая</button>
      <button type="button" className="secondary" disabled={!page.hasNext || page.loading} onClick={page.next}>Следующая</button>
    </div> : null}
  </>;
}

export function TasksPage() {
  const { dashboard } = useWorkspace();
  const search=useSearchParams(),task=search.get("task");
  if(task)return <AssignmentPage assignmentID={task}/>;
  return <><TaskSectionNav />{dashboard.user.role === "tutor" ? <TeacherTasks /> : <StudentTasks />}</>;
}

function StudentTasks() {
  const { dashboard, refresh } = useWorkspace();
  const search = useSearchParams();
	const [selectedID, setSelectedID] = useState("");
	const filter = Object.keys(studentFilters).find(label => studentFilters[label] === search.get("status")) ?? "Все";
	const query = (search.get("q") ?? "").slice(0, 100);
	const page = useAssignmentPage(dashboard.user.id, studentFilters[filter], query);
	const visible = page.items;
	const selected = visible.find((item) => item.id === selectedID) ?? null;
  const response = useAssignmentAnswer(selected, dashboard.user.id);
  const { answer, error } = response;

  function changeQuery(name: "status" | "q", value: string, replace = false) {
    const params = new URLSearchParams(search.toString());
    if (value) params.set(name, value);
    else if (name === "status") params.set(name, "");
    else params.delete(name);
    const url = params.size ? `/tasks?${params}` : "/tasks";
    if (replace) window.history.replaceState(null, "", url);
    else window.history.pushState(null, "", url);
  }

  async function submit() {
    if (!await response.submit()) return;
    page.reload();
    await refresh();
  }

  return (
    <section className="tasks-layout">
      <div className="page-title full"><h1>Задания</h1><p>Домашние работы и обратная связь преподавателя.</p></div>
      <div className="tasks-toolbar full">
        <div className="tabs" role="group" aria-label="Статус задания">{Object.entries(studentFilters).map(([label, value]) => <button key={label} type="button" aria-pressed={filter === label} className={filter === label ? "active" : ""} onClick={() => changeQuery("status", value)}>{label}</button>)}</div>
        <label className="search-field"><Icon name="search" size={19} /><input aria-label="Найти задание" placeholder="Найти задание" maxLength={100} value={query} onChange={(event) => changeQuery("q", event.target.value, true)} /></label>
      </div>
      {selected ? <article className="hero-card task-hero full">
        <BrandMark decorative />
        <div className="hero-content">
          <p className="eyebrow">{assignmentLabels[selected.status]}</p>
          <h2>{selected.title}</h2>
          {selected ? <p className="hero-meta"><Icon name="user" size={18} />{selected.topic}<span>·</span><Icon name="calendar" size={18} />Сдать до {formatDateTime(selected.due_at, dashboard.user.timezone)}</p> : null}
          {selected ? <div className="actions hero-actions"><Link className="button hero-primary" href={selected.kind==="material"||selected.html?`/tasks/${selected.id}`:"#task-work"}>Открыть задание <Icon name="arrow" size={18} /></Link></div> : null}
        </div>
      </article> : null}
      <section className="panel">
        <h2>Мои задания</h2>
        {!page.loading && !page.error && visible.length === 0 ? <p className="empty" role="status">{query || filter !== "Все" ? "По этому запросу заданий нет." : "Заданий пока нет."}</p> : visible.map((item) => (
          <button key={item.id} type="button" aria-pressed={selected?.id === item.id} className={selected?.id === item.id ? "task-row active" : "task-row"} onClick={() => setSelectedID(item.id)}>
            <span className={item.status === "assigned" && new Date(item.due_at) < new Date() ? "soft-icon terracotta-soft" : "soft-icon"}><Icon name="task" size={19} /></span>
            <span className="task-copy"><strong>{item.title}</strong><small>{assignmentLabels[item.status]} · до {formatDateTime(item.due_at, dashboard.user.timezone)}</small></span>
            <Icon name="chevron" size={18} />
          </button>
        ))}
        <AssignmentPaging page={page} />
      </section>
      <section className="panel" id="task-work">
        <h2>Работа</h2>
        {selected?.kind==="material"?<><p>{selected.body}</p><p className="muted">{selected.material?.exercise_ids.length} упражнений · {selected.material?.mode==="exam"?"Контрольная":"Тренировка"}</p><Link className="button" href={`/tasks/${selected.id}`}>{selected.status==="done"||selected.status==="submitted"?"Посмотреть результат":"Решать задание"}<Icon name="arrow" size={17}/></Link></>:selected ? (
          <>
            <p>{selected.body}</p>
            {selected.html?<Link className="button secondary" href={`/tasks/${selected.id}`}>Открыть HTML-урок<Icon name="arrow" size={17}/></Link>:null}
            <label>Ответ<textarea value={answer} onChange={(event) => response.change(event.target.value)} maxLength={8000} rows={7} disabled={!response.editable} /></label>
            {selected.feedback ? <p className="notice">Комментарий преподавателя: {selected.feedback}</p> : null}
            {response.warning ? <p className="field-error" role="status">{response.warning}</p> : null}
            {error ? <p className="field-error" role="alert">{error instanceof Error ? error.message : "Не удалось отправить работу"}</p> : null}
            {selected.score != null ? <p className="notice">Оценка: {selected.score} / {selected.max_score}</p> : null}
            {response.sent ? <p className="notice">Работа отправлена преподавателю</p> : selected.status === "assigned" || selected.status === "revision" ? <button type="button" onClick={submit} disabled={!response.editable || !answer.trim()}>Отправить на проверку</button> : null}
          </>
        ) : <p className="empty">Выберите задание.</p>}
      </section>
    </section>
  );
}

function TeacherTasks() {
  const { dashboard, refresh } = useWorkspace();
  const search = useSearchParams();
  const [title, setTitle] = useState("");
  const [subject, setSubject] = useState("");
  const [topic, setTopic] = useState("");
  const [body, setBody] = useState("");
  const [dueAt, setDueAt] = useState("");
  const [maxScore, setMaxScore] = useState(100);
  const [studentID, setStudentID] = useState(dashboard.relations[0]?.student_id ?? "");
  const [error, setError] = useState("");
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState(false);
  const [reviewAssignment, setReviewAssignment] = useState<Assignment | null>(null);
  const [reviewBusy, setReviewBusy] = useState(false);
  const [reviewStale, setReviewStale] = useState(false);
  const [reviewError, setReviewError] = useState("");
  const [score, setScore] = useState(0);
  const [feedback, setFeedback] = useState("");
  const filter = Object.keys(teacherFilters).find(label => teacherFilters[label] === search.get("status")) ?? "Все";
  const reviewPage = useAssignmentPage(dashboard.user.id, "review");
  const allPage = useAssignmentPage(dashboard.user.id, teacherFilters[filter]);
  const review = reviewPage.items;

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (creating) return;
    setCreating(true);
    setCreated(false);
    setError("");
    try {
      await productApi.createAssignment({
        studentID,
        title,
        subject,
        topic,
        body,
        dueAt: new Date(dueAt).toISOString(),
        maxScore
      });
      allPage.reload();
      await refresh();
      setTitle("");
      setBody("");
      setCreated(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось создать задание");
    } finally {
      setCreating(false);
    }
  }

  async function grade(revision: boolean) {
    if (!reviewAssignment || reviewBusy || reviewStale) return;
    setReviewBusy(true);
    setReviewError("");
    try {
      await productApi.gradeAssignment(reviewAssignment.id, score, feedback, revision, reviewAssignment.submission_revision);
      reviewPage.reload();
      allPage.reload();
      await refresh();
      setReviewAssignment(null);
      setFeedback("");
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setReviewStale(true);
        setReviewError("Ответ ученика изменён. Перечитайте его перед проверкой.");
      } else {
        setReviewError(err instanceof Error ? err.message : "Не удалось проверить работу");
      }
    } finally {
      setReviewBusy(false);
    }
  }

  async function rereadReview() {
    if (!reviewAssignment || reviewBusy) return;
    setReviewBusy(true);
    setReviewError("");
    try {
      const current = await productApi.assignment(reviewAssignment.id);
      setReviewAssignment(current.status === "submitted" ? current : null);
      setScore(current.score ?? 0);
      setFeedback(current.feedback);
      setReviewStale(false);
      reviewPage.reload();
      allPage.reload();
      await refresh();
    } catch (err) {
      setReviewError(err instanceof Error ? err.message : "Не удалось перечитать ответ");
    } finally {
      setReviewBusy(false);
    }
  }

  return (
    <section className="tasks-layout teacher">
      <div className="page-title full page-title-action"><div><h1>Задания</h1><p>Создавайте задания, проверяйте работы и следите за результатами учеников.</p></div><a className="button" href="#create-assignment"><Icon name="plus" />Создать задание</a></div>
      <section className="panel" id="review-assignments">
        <h2>Нужно проверить</h2>
        {reviewError ? <p className="field-error" role="alert">{reviewError}</p> : null}
        {!reviewPage.loading && !reviewPage.error && review.length === 0 ? <p className="empty">Работ на проверку нет.</p> : review.map((latest) => {
          const item = reviewAssignment?.id === latest.id ? reviewAssignment : latest;
          return (
          <div key={item.id} className="review-card">
            <strong>{item.student_name}</strong>
            <span>{item.title}</span>
            <p>{item.answer || "Ответ пока не сохранён."}</p>
            {reviewAssignment?.id === item.id ? <><label>Баллы<input type="number" min={0} max={item.max_score} disabled={reviewBusy} value={score} onChange={(event) => setScore(Number(event.target.value))} /></label><label>Комментарий<textarea disabled={reviewBusy} value={feedback} onChange={(event) => setFeedback(event.target.value)} /></label><div className="actions"><button type="button" disabled={reviewBusy || reviewStale} onClick={() => void grade(false)}>Принять</button><button type="button" className="secondary" disabled={reviewBusy || reviewStale} onClick={() => void grade(true)}>На исправление</button><button type="button" className="secondary" disabled={reviewBusy} onClick={() => void rereadReview()}>Перечитать ответ</button></div></> : <button type="button" disabled={reviewBusy} onClick={() => { setReviewAssignment(item); setReviewStale(false); setReviewError(""); setScore(0); setFeedback(""); }}>Проверить</button>}
          </div>
          );
        })}
        <AssignmentPaging page={reviewPage} />
      </section>
      <MaterialAssignmentComposer onAssigned={allPage.reload}/>
      <section className="panel" id="create-assignment">
        <h2>Текстовое задание</h2>
        <form className="form-stack" onSubmit={create} aria-busy={creating}>
          <label>Ученик<Select value={studentID} onChange={(event) => setStudentID(event.target.value)} required>{dashboard.relations.map((relation) => <option key={relation.id} value={relation.student_id}>{dashboard.conversations.find((item) => item.student_id === relation.student_id)?.student_name ?? relation.student_id}</option>)}</Select></label>
          <label>Название<input value={title} onChange={(event) => setTitle(event.target.value)} required /></label>
          <label>Предмет<input value={subject} onChange={(event) => setSubject(event.target.value)} /></label>
          <label>Тема<input value={topic} onChange={(event) => setTopic(event.target.value)} /></label>
          <label>Условие<textarea value={body} onChange={(event) => setBody(event.target.value)} rows={5} required /></label>
          <label>Срок сдачи<input type="datetime-local" value={dueAt} onChange={(event) => setDueAt(event.target.value)} required /></label>
          <label>Максимум баллов<input type="number" min={1} max={1000} value={maxScore} onChange={(event) => setMaxScore(Number(event.target.value))} required /></label>
          {error ? <p className="field-error" role="alert">{error}</p> : null}
          {created ? <p className="notice" role="status">Задание назначено ученику.</p> : null}
          <button type="submit" disabled={!studentID || creating}>{creating ? "Назначаем…" : "Назначить задание"}</button>
        </form>
      </section>
      <section className="panel full">
        <h2>Все задания</h2>
        <div className="tabs" role="group" aria-label="Статус задания">{Object.entries(teacherFilters).map(([label, status]) => <button key={label} type="button" aria-pressed={filter === label} className={filter === label ? "active" : ""} onClick={() => {
          const params = new URLSearchParams(search.toString());
          if (status) params.set("status", status);
          else params.delete("status");
          window.history.pushState(null, "", params.size ? `/tasks?${params}` : "/tasks");
        }}>{label}</button>)}</div>
        {!allPage.loading && !allPage.error && allPage.items.length === 0 ? <p className="empty">Заданий нет.</p> : null}
        {allPage.items.map((item) => <div className="task-row static" key={item.id}><strong>{item.title}</strong><span>{item.student_name} · {assignmentLabels[item.status]} · {formatDateTime(item.due_at, dashboard.user.timezone)}</span><Link className="inline-link" href={`/tasks/${item.id}`}>{item.kind==="material"?"Результаты":"Открыть"}<Icon name="arrow" size={16}/></Link></div>)}
        <AssignmentPaging page={allPage} />
      </section>
    </section>
  );
}
