"use client";
import Link from "next/link";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { productApi } from "../../shared/api/client";
import { useWorkspace } from "../app-shell/AppShell";
import { dateInTimeZone, formatDateTime, formatTime, todayISO } from "../../shared/lib/date";
import { BrandMark } from "../ui/Brand";
import { Icon } from "../ui/Icon";
import { TeacherTools } from "./TeacherTools";
import { TeacherDashboardLayout } from "./TeacherDashboardLayout";
import styles from "./TeacherDashboard.module.css";

const weekDays = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

export function DashboardPage() {
  const { dashboard } = useWorkspace();
  return dashboard.user.role === "tutor" ? <TeacherDashboard key={dashboard.user.id} /> : <StudentDashboard />;
}

function LessonHero() {
  const { dashboard } = useWorkspace();
  const now = new Date();
  const lesson = dashboard.lessons.filter(item => item.status === "scheduled" && Date.parse(item.ends_at) > now.getTime())
    .sort((first, second) => Date.parse(first.starts_at) - Date.parse(second.starts_at))[0];

  return (
    <article className="hero-card dashboard-hero">
      <BrandMark decorative />
      <div className="hero-content">
        <p className="eyebrow">Ближайшее занятие</p>
        <h2>{lesson?.title ?? "Расписание свободно"}</h2>
        {lesson ? <p className="hero-meta"><Icon name="calendar" size={19} />{formatDateTime(lesson.starts_at, dashboard.user.timezone)}</p> : null}
        <div className="actions hero-actions">
          <Link className="button hero-primary" href={lesson ? `/calendar?view=day&date=${dateInTimeZone(lesson.starts_at, dashboard.user.timezone)}&lesson=${lesson.id}` : "/calendar?view=day"}>{!lesson ? "Открыть календарь" : "Открыть занятие"}<Icon name="arrow" size={19} /></Link>
          <Link className="button hero-secondary" href="/messages">Написать преподавателю</Link>
        </div>
      </div>
    </article>
  );
}

function TodayCard() {
  const { dashboard } = useWorkspace();
  const today = new Date(`${todayISO(dashboard.user.timezone)}T12:00:00`);
  const todayLessons = dashboard.lessons.filter((lesson) => dateInTimeZone(lesson.starts_at, dashboard.user.timezone) === todayISO(dashboard.user.timezone)).sort((a, b) => a.starts_at.localeCompare(b.starts_at));
  return (
    <aside className="panel today-card">
      <div className="section-head">
        <div><h2>Сегодня</h2><p className="muted">{new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", weekday: "long" }).format(today)}</p></div>
        <span className="soft-icon"><Icon name="calendar" /></span>
      </div>
      <div className="today-list">
        {todayLessons.length === 0 ? <p className="empty">На сегодня событий нет.</p> : todayLessons.slice(0, 3).map((lesson, index) => (
          <div key={lesson.id} className="today-row">
            <span className={index % 2 ? "event-dot orange" : "event-dot"} />
            <strong>{formatTime(lesson.starts_at, dashboard.user.timezone)}</strong>
            <span><b>{lesson.title}</b><small>{formatTime(lesson.ends_at, dashboard.user.timezone)} · занятие</small></span>
          </div>
        ))}
      </div>
      <Link className="inline-link arrow-link" href="/calendar">Открыть календарь <Icon name="arrow" size={18} /></Link>
    </aside>
  );
}

function WeekStrip() {
  const { dashboard } = useWorkspace();
  const monday = new Date(`${todayISO(dashboard.user.timezone)}T12:00:00`);
  monday.setDate(monday.getDate() - (monday.getDay() + 6) % 7);
  return (
    <article className="panel week-card">
      <div className="section-head"><h2>Расписание</h2><Link className="inline-link arrow-link" href="/calendar?view=week">Полный календарь <Icon name="arrow" size={18} /></Link></div>
      <div className="week-strip">
        {weekDays.map((day, index) => {
          const date = new Date(monday);
          date.setDate(monday.getDate() + index);
          const lesson = dashboard.lessons.find((item) => dateInTimeZone(item.starts_at, dashboard.user.timezone) === `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`);
          return (
            <div className={date.toDateString() === new Date(`${todayISO(dashboard.user.timezone)}T12:00:00`).toDateString() ? "week-day active" : "week-day"} key={day}>
              <span>{day}</span><strong>{date.getDate()}</strong>
              {lesson ? <small>{formatTime(lesson.starts_at, dashboard.user.timezone)}<b>{lesson.title}</b></small> : <small className="free">—</small>}
            </div>
          );
        })}
      </div>
    </article>
  );
}

function StudentDashboard() {
  const { dashboard } = useWorkspace();
  const currentTask = dashboard.assignments.filter(item => item.status === "assigned" || item.status === "revision")
    .sort((first, second) => Date.parse(first.due_at) - Date.parse(second.due_at))[0];
  const checkedTask = dashboard.assignments.find(item => item.status === "done");
  const lastConversation = dashboard.conversations[0];

  return (
    <section className="dashboard-page">
      <div className="page-title">
        <h1>Добрый день, {dashboard.user.display_name}!</h1>
      </div>
      <div className="dashboard-primary">
        <LessonHero />
        <TodayCard />
      </div>
      <div className="dashboard-cards">
        <article className="panel summary-card task-summary">
          <div className="summary-heading"><span className="soft-icon terracotta-soft"><Icon name="task" /></span><h2>Нужно сделать</h2></div>
          {currentTask ? (
            <>
              <strong className="summary-title">{currentTask.title}</strong>
              <p>{currentTask.topic}</p>
              <p className="deadline"><Icon name="clock" size={18} />До {formatDateTime(currentTask.due_at, dashboard.user.timezone)}</p>
              <Link className="button terracotta" href={`/tasks/${currentTask.id}`}>{currentTask.status === "revision" ? "Доработать" : currentTask.material?.attempt ? "Продолжить" : "Открыть задание"} <Icon name="arrow" size={18} /></Link>
            </>
          ) : <p className="empty">Заданий к выполнению пока нет.</p>}
        </article>
        <article className="panel summary-card">
          <div className="summary-heading"><span className="soft-icon"><Icon name="chart" /></span><h2>Результаты</h2></div>
          {checkedTask ? <>
            <strong className="summary-title">{checkedTask.title}</strong>
            {checkedTask.score != null && <p>{checkedTask.score} из {checkedTask.max_score} баллов</p>}
            <Link className="inline-link arrow-link" href={`/tasks/${checkedTask.id}`}>Открыть проверенную работу <Icon name="arrow" size={18} /></Link>
          </> : <p className="empty">Проверенных работ пока нет.</p>}
          <Link className="inline-link arrow-link" href="/tasks/review">Перейти к повторению <Icon name="arrow" size={18} /></Link>
        </article>
        <article className="panel summary-card">
          <div className="summary-heading"><span className="soft-icon"><Icon name="chat" /></span><h2>Сообщения</h2></div>
          {lastConversation ? <><strong className="summary-title">{lastConversation.tutor_name}</strong><p>{lastConversation.last_message || "Сообщений пока нет."}</p></> : <p className="empty">Диалог появится после подтверждения связи.</p>}
          <Link className="inline-link arrow-link" href={lastConversation ? `/messages?conversation=${lastConversation.id}` : "/messages"}>Открыть сообщения <Icon name="arrow" size={18} /></Link>
        </article>
      </div>
      <WeekStrip />
    </section>
  );
}

function TeacherDashboard() {
  const { dashboard } = useWorkspace();
  const { user, assignments, conversations, relations, lessons } = dashboard;
  const now = new Date();
  const today = dateInTimeZone(now.toISOString(), user.timezone);
  const todayLabel = new Intl.DateTimeFormat("ru-RU", {
    weekday: "long", day: "numeric", month: "long", timeZone: user.timezone,
  }).format(now);
  const upcoming = lessons
    .filter((lesson) => lesson.status === "scheduled" && new Date(lesson.ends_at) > now)
    .sort((first, second) => Date.parse(first.starts_at) - Date.parse(second.starts_at));
  const todayLessons = upcoming.filter((lesson) => dateInTimeZone(lesson.starts_at, user.timezone) === today);
  const schedule = todayLessons.length ? todayLessons.slice(0, 3) : upcoming.slice(0, 1);
  const review = assignments.filter((assignment) => assignment.status === "submitted");
  const chats = new Map(conversations.map((conversation) => [conversation.student_id, conversation]));
  const students = relations.filter((relation) => relation.status === "active");

  const [showAllStudents, setShowAllStudents] = useState(false);
  const [studentQuery, setStudentQuery] = useState("");
  const filteredStudents = students.filter(student => (chats.get(student.student_id)?.student_name ?? "Ученик")
    .toLocaleLowerCase("ru").includes(studentQuery.trim().toLocaleLowerCase("ru")));
  const visibleStudents = showAllStudents ? filteredStudents : students.slice(0, 4);

  const work = (
    <div className={`panel ${styles.workspace}`}>
      <section className={styles.workspaceSection} aria-labelledby="teacher-schedule">
        <div className={styles.sectionHeader}>
          <h2 id="teacher-schedule">Расписание</h2>
          <Link className={styles.sectionLink} href={`/calendar?view=day&date=${today}`}>Календарь <Icon name="arrow" size={16} /></Link>
        </div>
        {schedule.length ? (
          <ul className={styles.rows}>
            {schedule.map((lesson) => (
              <li key={lesson.id}>
                <Link className={styles.scheduleRow} href={`/calendar?view=day&date=${dateInTimeZone(lesson.starts_at, user.timezone)}&lesson=${lesson.id}`}>
                  <time dateTime={lesson.starts_at}>{formatTime(lesson.starts_at, user.timezone)}</time>
                  <span className={styles.rowCopy}>
                    <strong>{lesson.title}</strong>
                    {!todayLessons.length ? <small>{formatDateTime(lesson.starts_at, user.timezone)}</small> : null}
                  </span>
                  <Icon name="chevron" size={16} />
                </Link>
              </li>
            ))}
          </ul>
        ) : <p className={styles.empty}>Ближайших занятий нет.</p>}
      </section>

      <section className={styles.workspaceSection} aria-labelledby="teacher-review">
        <div className={styles.sectionHeader}>
          <h2 id="teacher-review">На проверке{review.length ? <span className={styles.count}>{review.length}</span> : null}</h2>
          {review.length ? <Link className={styles.sectionLink} href="/tasks?status=submitted#review-assignments">Все работы <Icon name="arrow" size={16} /></Link> : null}
        </div>
        {review.length ? (
          <ul className={styles.rows}>
            {review.slice(0, 3).map((assignment) => (
              <li key={assignment.id}>
                <Link className={styles.reviewRow} href={`/tasks/${assignment.id}`}>
                  <span className={styles.rowCopy}>
                    <strong>{assignment.title}</strong>
                    <small>{assignment.student_name}</small>
                  </span>
                  <Icon name="chevron" size={16} />
                </Link>
              </li>
            ))}
          </ul>
        ) : <p className={styles.empty}>Новых работ нет.</p>}
      </section>
    </div>
  );

  const roster = (
    <section className={`panel ${styles.students}`} aria-labelledby="teacher-students">
      <div className={styles.sectionHeader}>
        <h2 id="teacher-students">Ученики</h2>
        {students.length > 4 && (
          <button className={styles.listToggle} type="button" aria-expanded={showAllStudents} aria-controls="teacher-roster" onClick={() => setShowAllStudents(!showAllStudents)}>
            {showAllStudents ? "Свернуть список" : `Все ученики (${students.length})`}
          </button>
        )}
      </div>
      {showAllStudents ? <label className="search-field teacher-roster-search"><Icon name="search" size={18} /><input aria-label="Найти ученика" placeholder="Найти ученика" value={studentQuery} onChange={event => setStudentQuery(event.target.value)} /></label> : null}
      {students.length ? (
        <ul className={styles.rows} id="teacher-roster">
          {visibleStudents.map(student => {
            const chat = chats.get(student.student_id);
            const name = chat?.student_name || "Ученик";
            return (
              <li key={student.id}>
                <Link className={styles.studentRow} href={chat ? `/messages?conversation=${chat.id}` : "/messages"} aria-label={`Сообщения: ${name}`}>
                  <span className={styles.avatar} aria-hidden="true">{name.slice(0, 1)}</span>
                  <span className={styles.rowCopy}>
                    <strong>{name}</strong>
                    {chat?.last_message ? <small className={styles.message}>{chat.last_message}</small> : null}
                  </span>
                  <Icon name="chat" size={18} />
                </Link>
              </li>
            );
          })}
        </ul>
      ) : <p className={styles.empty}>Учеников пока нет.</p>}
      {showAllStudents && !visibleStudents.length ? <p className={styles.empty} role="status">По этому запросу учеников нет.</p> : null}
      <InviteStudent />
    </section>
  );

  return (
    <TeacherDashboardLayout
      userID={user.id}
      heading={<><h1>Добрый день, {user.display_name}!</h1><time dateTime={today}>{todayLabel}</time>
        <div className="actions teacher-quick-actions">
          {students.length ? <Link className="button" href="/calendar?view=day&action=create"><Icon name="plus" size={18} />Добавить занятие</Link> :
            <a className="button" href="#invite-student"><Icon name="plus" size={18} />Пригласить ученика</a>}
          {students.length ? <Link className="button secondary" href="/tasks#create-assignment">Создать задание</Link> : null}
        </div>
      </>}
      sections={{ work, students: roster, tools: <TeacherTools /> }}
    />
  );
}

function InviteStudent() {
  const disclosure = useRef<HTMLDetailsElement>(null);
  const [inviteLink, setInviteLink] = useState("");
  const [inviteError, setInviteError] = useState("");
  const [inviting, setInviting] = useState(false);

  useEffect(() => {
    function revealInvitation() {
      if (window.location.hash === "#invite-student" && disclosure.current) {
        disclosure.current.open = true;
        disclosure.current.scrollIntoView({ block: "nearest" });
      }
    }

    revealInvitation();
    window.addEventListener("hashchange", revealInvitation);
    return () => window.removeEventListener("hashchange", revealInvitation);
  }, []);

  async function invite(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inviting) return;
    const data = new FormData(event.currentTarget);
    setInviting(true);
    setInviteError("");
    setInviteLink("");
    try {
      const result = await productApi.createInvitation(String(data.get("email")), String(data.get("name")));
      setInviteLink(new URL(result.accept_url, window.location.origin).href);
    } catch (error) {
      setInviteError(error instanceof Error ? error.message : "Не удалось создать приглашение");
    } finally {
      setInviting(false);
    }
  }

  return (
    <details className={styles.invitation} id="invite-student" ref={disclosure}>
      <summary><Icon name="plus" size={17} />Пригласить ученика</summary>
      <form className={`form-stack ${styles.inviteForm}`} onSubmit={invite}>
        <label>Почта ученика<input name="email" type="email" required /></label>
        <label>Имя ученика<input name="name" /></label>
        <button disabled={inviting}>{inviting ? "Создаём…" : "Создать приглашение"}</button>
      </form>
      {inviteLink ? (
        <label className={styles.inviteResult}>Ссылка для ученика
          <input readOnly value={inviteLink} onFocus={(event) => event.currentTarget.select()} />
        </label>
      ) : null}
      {inviteError ? <p className="field-error" role="alert">{inviteError}</p> : null}
    </details>
  );
}
