"use client";
import { Select } from "../ui/Select";


import { FormEvent, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import {calendarApi} from "../../shared/api/calendar";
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
import { AssignmentFileLinks, AssignmentFilePicker } from "./AssignmentFiles";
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
	const listed = visible.find(item => item.id === selectedID) ?? null;
  const detailID = listed?.id;
  const detailKey = detailID ? `${detailID}:${listed?.submission_revision}:${listed?.status}` : "";
  const [detail, setDetail] = useState<{ key: string; assignment?: Assignment; error?: string }>();
  const [detailRetry, setDetailRetry] = useState(0);
  useEffect(() => {
    if (!detailID) return;
    const controller = new AbortController();
    productApi.assignment(detailID, controller.signal)
      .then(assignment => { if (!controller.signal.aborted) setDetail({ key: detailKey, assignment }); })
      .catch(error => { if (!controller.signal.aborted) setDetail({ key: detailKey, error: error instanceof Error ? error.message : "Не удалось открыть задание" }); });
    return () => controller.abort();
  }, [detailID, detailKey, detailRetry]);
  const current = detail?.key === detailKey ? detail : undefined;
  const selectedDetail = current?.assignment;
  const selected = selectedDetail ?? listed;
  const hasHTML = selectedDetail ? Boolean(selectedDetail.html) : listed?.has_html;
  const response = useAssignmentAnswer(selectedDetail ?? null, dashboard.user.id);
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
    await refresh("notifications");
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
          <div className="actions hero-actions"><Link className="button hero-primary" href={selected.kind!=="text"||hasHTML?`/tasks/${selected.id}`:"#task-work"}>Открыть задание <Icon name="arrow" size={18} /></Link></div>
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
        {!selected ? <p className="empty">Выберите задание.</p>
          : !current ? <p role="status" className="muted">Загружаем задание…</p>
          : current.error ? <div className="actions"><p role="alert">{current.error}</p><button type="button" className="secondary" onClick={() => { setDetail(undefined); setDetailRetry(value => value + 1); }}>Повторить</button></div>
          : selectedDetail && selectedDetail.kind !== "text" ? <>
            <p>{selectedDetail.body}</p>{selectedDetail.kind === "material" ? <p className="muted">{selectedDetail.material?.exercise_ids.length} упражнений · {selectedDetail.material?.mode==="exam"?"Контрольная":"Тренировка"}</p> : null}
            <Link className="button" href={`/tasks/${selectedDetail.id}`}>{selectedDetail.status==="done"||selectedDetail.status==="submitted"?"Посмотреть результат":"Решать задание"}<Icon name="arrow" size={17}/></Link>
          </> : selectedDetail ? (
          <>
            <p>{selectedDetail.body}</p>
            <AssignmentFileLinks assignment={selectedDetail} purpose="condition"/>
            <AssignmentFileLinks assignment={selectedDetail} purpose="submission"/>
            {selectedDetail.html?<Link className="button secondary" href={`/tasks/${selectedDetail.id}`}>Открыть HTML-урок<Icon name="arrow" size={17}/></Link>:null}
            <label>Ответ<textarea value={answer} onChange={(event) => response.change(event.target.value)} maxLength={8000} rows={7} disabled={!response.editable} /></label>
            {!response.sent && ["assigned", "revision"].includes(selectedDetail.status) ? <AssignmentFilePicker key={detailKey} files={response.files} change={response.changeFiles} disabled={!response.editable} replacement={response.hasSavedFiles}/> : null}
            {selectedDetail.feedback ? <p className="notice">Комментарий преподавателя: {selectedDetail.feedback}</p> : null}
            {response.warning ? <p className="field-error" role="status">{response.warning}</p> : null}
            {error ? <p className="field-error" role="alert">{error instanceof Error ? error.message : "Не удалось отправить работу"}</p> : null}
            {selectedDetail.score != null ? <p className="notice">Оценка: {selectedDetail.score} / {selectedDetail.max_score}</p> : null}
            {response.sent || selectedDetail.status === "submitted" ? <p className="notice" role="status">Работа отправлена преподавателю</p> : selectedDetail.status === "assigned" || selectedDetail.status === "revision" ? <button type="button" onClick={submit} disabled={!response.canSubmit}>Отправить на проверку</button> : null}
          </>
        ) : null}
      </section>
    </section>
  );
}

function TeacherTasks() {
  const { dashboard, refresh } = useWorkspace();
  const search = useSearchParams();
  const edited = useRef({ title: false, topic: false });
  const [title, setTitle] = useState("");
  const [subject, setSubject] = useState("");
  const [topic, setTopic] = useState("");
  const [body, setBody] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [dueAt, setDueAt] = useState("");
  const [maxScore, setMaxScore] = useState(100);
  const [error, setError] = useState("");
  const selectedLesson=search.get("fromLesson");
  const selectedStudent=dashboard.relations.find(r=>r.student_id===search.get("student"))?.student_id;
  const [studentID, setStudentID] = useState(selectedStudent??dashboard.relations[0]?.student_id??"");
  const [linked,setLinked]=useState(true);
  const sourceLesson=linked&&studentID===selectedStudent?selectedLesson:undefined;
  useEffect(()=>{
    if(!sourceLesson)return;
    const c=new AbortController();
    calendarApi.workflow(sourceLesson,c.signal).then(w=>{
      if(c.signal.aborted)return;
      if (!edited.current.topic) setTopic(old=>old||Array.from(w.topic).slice(0,30).join(""));
      if (!edited.current.title) setTitle(old=>old||("ДЗ · "+Array.from(w.topic||"После занятия").slice(0,40).join("")));
    }).catch(()=>{if(!c.signal.aborted)setError("Проверьте связь с занятием.");});
    return ()=>c.abort();
  },[sourceLesson]);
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
    if (creating || (!body.trim() && !files.length)) return;
    setCreating(true);
    setCreated(false);
    setError("");
    try {
      await productApi.createAssignment({
        sourceLessonID:sourceLesson||undefined,
        studentID,
        title,
        subject,
        topic,
        body,
        dueAt: new Date(dueAt).toISOString(),
        maxScore,
        files
      });
      setLinked(false);
      allPage.reload();
      await refresh("notifications");
      setTitle("");
      setBody("");
      setFiles([]);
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
      await refresh("notifications");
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

  async function loadReview(id: string, reread = false) {
    if (reviewBusy) return;
    setReviewBusy(true);
    setReviewError("");
    try {
      const current = await productApi.assignment(id);
      const submitted = current.status === "submitted";
      setReviewAssignment(submitted ? current : null);
      setScore(current.score ?? 0);
      setFeedback(current.feedback);
      setReviewStale(false);
      if (!submitted || reread) {
        reviewPage.reload();
        allPage.reload();
      }
      if (reread) {
        await refresh("notifications");
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 404) {
        setReviewAssignment(current => current?.id === id ? null : current);
        reviewPage.reload();
        allPage.reload();
      }
      setReviewError(err instanceof Error ? err.message : "Не удалось перечитать ответ");
    } finally {
      setReviewBusy(false);
    }
  }

  return (
    <section className="tasks-layout teacher">
      <div className="page-title full page-title-action"><div><h1>Задания</h1><p>Создавайте задания, проверяйте работы и следите за результатами учеников.</p></div><div className="actions"><Link className="button" href={sourceLesson ? `/tasks/homework?fromLesson=${encodeURIComponent(sourceLesson)}&student=${encodeURIComponent(studentID)}` : "/tasks/homework"}><Icon name="plus" />Работа из файла</Link><a className="button secondary" href="#create-assignment">Создать задание</a></div></div>
      <section className="panel" id="review-assignments">
        <h2>Нужно проверить</h2>
        {reviewError ? <p className="field-error" role="alert">{reviewError}</p> : null}
        {!reviewPage.loading && !reviewPage.error && review.length === 0 ? <p className="empty">Работ на проверку нет.</p> : review.map((item) => {
          const opened = reviewAssignment?.id === item.id ? reviewAssignment : null;
          return (
          <div key={item.id} className="review-card">
            <strong>{item.student_name}</strong>
            <span>{item.title}</span>
            {opened ? <>
              {opened.answer ? <p>{opened.answer}</p> : null}
              <AssignmentFileLinks assignment={opened} purpose="submission"/>
              <label>Баллы<input type="number" min={0} max={opened.max_score} disabled={reviewBusy} value={score} onChange={(event) => setScore(Number(event.target.value))} /></label>
              <label>Комментарий<textarea disabled={reviewBusy} value={feedback} onChange={(event) => setFeedback(event.target.value)} /></label>
              <div className="actions"><button type="button" disabled={reviewBusy || reviewStale} onClick={() => void grade(false)}>Принять</button><button type="button" className="secondary" disabled={reviewBusy || reviewStale} onClick={() => void grade(true)}>На исправление</button><button type="button" className="secondary" disabled={reviewBusy} onClick={() => void loadReview(item.id, true)}>Перечитать ответ</button></div>
            </> : item.kind === "file" ? <Link className="button" href={`/tasks/${item.id}`}>Проверить</Link> : <button type="button" disabled={reviewBusy} onClick={() => void loadReview(item.id)}>Проверить</button>}
          </div>
          );
        })}
        <AssignmentPaging page={reviewPage} />
      </section>
      <MaterialAssignmentComposer onAssigned={allPage.reload}/>
      <section className="panel" id="create-assignment">
        <h2>Домашнее задание</h2>
        {sourceLesson&&<p>После выдачи напоминание по этому уроку будет закрыто. <Link className="inline-link" href={`/tasks/homework?fromLesson=${encodeURIComponent(sourceLesson)}&student=${encodeURIComponent(studentID)}`}>Выдать работу из файла</Link> <button className="secondary" type="button" onClick={()=>setLinked(false)}>Отвязать от урока</button></p>}
        <form className="form-stack" onSubmit={create} aria-busy={creating}>
          <label>Ученик<Select value={studentID} onChange={(event) => setStudentID(event.target.value)} required>{dashboard.relations.map((relation) => <option key={relation.id} value={relation.student_id}>{dashboard.conversations.find((item) => item.student_id === relation.student_id)?.student_name ?? relation.student_id}</option>)}</Select></label>
          <label>Название<input value={title} onFocus={() => { edited.current.title = true; }} onChange={(event) => setTitle(event.target.value)} required /></label>
          <label>Предмет<input value={subject} onChange={(event) => setSubject(event.target.value)} /></label>
          <label>Тема<input value={topic} onFocus={() => { edited.current.topic = true; }} onChange={(event) => setTopic(event.target.value)} /></label>
          <label>Условие<textarea value={body} onChange={(event) => setBody(event.target.value)} rows={5} required={!files.length} /></label>
          <AssignmentFilePicker files={files} change={setFiles} disabled={creating}/>
          <label>Срок сдачи<input type="datetime-local" value={dueAt} onChange={(event) => setDueAt(event.target.value)} required /></label>
          <label>Максимум баллов<input type="number" min={1} max={1000} value={maxScore} onChange={(event) => setMaxScore(Number(event.target.value))} required /></label>
          {error ? <p className="field-error" role="alert">{error}</p> : null}
          {created ? <p className="notice" role="status">Задание назначено ученику.</p> : null}
          <button type="submit" disabled={!studentID || creating || (!body.trim() && !files.length)}>{creating ? "Назначаем…" : "Назначить задание"}</button>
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
