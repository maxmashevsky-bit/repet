"use client";
import Link from "next/link";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { productApi } from "../../shared/api/client";
import type { Lesson } from "../../shared/api/types";
import { useWorkspace } from "../app-shell/AppShell";
import { dateInTimeZone, formatDateTime, formatTime, todayISO } from "../../shared/lib/date";
import { BrandMark } from "../ui/Brand";
import { Icon } from "../ui/Icon";
import { TeacherTools } from "./TeacherTools";
import { TeacherDashboardLayout } from "./TeacherDashboardLayout";
import { TeacherDashboardSummary } from "./TeacherDashboardSummary";
import styles from "./TeacherDashboard.module.css";

const weekDays = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

export function DashboardPage() {
  const { dashboard } = useWorkspace();
  return dashboard.user.role === "tutor" ? <TeacherDashboard key={dashboard.user.id} /> : <StudentDashboard />;
}

function lessonHref(lesson: Lesson, timezone: string) {
  return `/calendar?view=day&date=${dateInTimeZone(lesson.starts_at, timezone)}&lesson=${lesson.id}`;
}

function LessonHero({lesson, timezone, contact}: {
  lesson?: Lesson;
  timezone: string;
  contact?: {label: string; href: string; name?: string};
}) {
  const date = lesson ? new Intl.DateTimeFormat("ru-RU", {day:"numeric", month:"long", timeZone: timezone}).format(new Date(lesson.starts_at)) : "";

  return (
    <article className="hero-card dashboard-hero">
      <BrandMark decorative />
      <div className="hero-content">
        <p className="eyebrow">Ближайшее занятие</p>
        <h2>{lesson?.title ?? "Расписание свободно"}</h2>
        {lesson ? <p className="hero-meta"><Icon name="calendar" size={19} />{date} · {formatTime(lesson.starts_at, timezone)}–{formatTime(lesson.ends_at, timezone)}</p> : null}
        {contact?.name && <p className="hero-topic">{contact.name}</p>}
        <div className="actions hero-actions">
          <Link className="button hero-primary" href={lesson ? lessonHref(lesson, timezone) : "/calendar?view=day"}>{lesson ? "Открыть занятие" : "Открыть календарь"}</Link>
          {contact && <Link className="button hero-secondary" href={contact.href}>{contact.label}</Link>}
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
            <span><Link className="inline-link" href={lessonHref(lesson, dashboard.user.timezone)}>{lesson.title}</Link><small>{lesson.status === "completed" ? "Завершено" : lesson.status === "cancelled" ? "Отменено" : "До " + formatTime(lesson.ends_at, dashboard.user.timezone)}</small></span>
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
  const { open: currentTask, checked: checkedTask } = dashboard.assignment_summary;
  const lastConversation = dashboard.conversations[0];
  const now = new Date();
  const nextLesson = dashboard.lessons
    .filter(lesson => lesson.status === "scheduled" && Date.parse(lesson.ends_at) > now.getTime())
    .sort((first, second) => Date.parse(first.starts_at) - Date.parse(second.starts_at))[0];
  const nextTutor = dashboard.conversations.find(conversation => conversation.tutor_id === nextLesson?.tutor_id);

  return (
    <section className="dashboard-page">
      <div className="page-title page-title-action">
        <div><h1>Добрый день, {dashboard.user.display_name}!</h1></div>
        <div className="actions">
          <Link className="button secondary" href="/family#billing">Оплата и баланс</Link>
          <Link className="button secondary" href="/tasks/progress"><Icon name="chart" size={18} />Мой прогресс</Link>
        </div>
      </div>
      <div className="dashboard-primary">
        <LessonHero lesson={nextLesson} timezone={dashboard.user.timezone} contact={{
          label: "Написать преподавателю", name: nextTutor?.tutor_name,
          href: nextTutor ? `/messages?conversation=${nextTutor.id}` : "/messages",
        }} />
        <TodayCard />
      </div>
      <div className="dashboard-primary">
        <article className="panel summary-card task-summary">
          <div className="section-head summary-heading">
            <h2>Что нужно сделать</h2>
            <Link className="inline-link" href="/tasks">Все задания <Icon name="chevron" size={16} /></Link>
          </div>
          {currentTask ? (
            <>
              <strong className="summary-title">{currentTask.title}</strong>
              <p>{currentTask.topic}</p>
              <p className="deadline"><Icon name="clock" size={18} />До {formatDateTime(currentTask.due_at, dashboard.user.timezone)}</p>
              <Link className="button terracotta" href={`/tasks/${currentTask.id}`}>{currentTask.status === "revision" ? "Доработать" : currentTask.started ? "Продолжить" : "Открыть задание"} <Icon name="arrow" size={18} /></Link>
            </>
          ) : <p className="empty">Заданий к выполнению пока нет.</p>}
        </article>
        <article className="panel summary-card">
          <div className="summary-heading"><h2>Последняя проверка</h2></div>
          {checkedTask ? <>
            <strong className="summary-title">{checkedTask.title}</strong>
            {checkedTask.score != null && <p>{checkedTask.score} из {checkedTask.max_score} баллов</p>}
            <Link className="inline-link arrow-link" href={`/tasks/${checkedTask.id}`}>Открыть проверенную работу <Icon name="arrow" size={18} /></Link>
          </> : <p className="empty">Проверенных работ пока нет.</p>}
          <Link className="inline-link arrow-link" href="/tasks/review">Перейти к повторению <Icon name="arrow" size={18} /></Link>
        </article>
      </div>
      <WeekStrip />
      <article className="panel summary-card">
          <div className="summary-heading"><span className="soft-icon"><Icon name="chat" /></span><h2>Сообщения</h2></div>
          {lastConversation ? <><strong className="summary-title">{lastConversation.tutor_name}</strong><p>{lastConversation.last_message || "Сообщений пока нет."}</p></> : <p className="empty">Диалог появится после подтверждения связи.</p>}
          <Link className="inline-link arrow-link" href={lastConversation ? `/messages?conversation=${lastConversation.id}` : "/messages"}>Открыть сообщения <Icon name="arrow" size={18} /></Link>
      </article>
    </section>
  );
}

function TeacherDashboard() {
  const { dashboard } = useWorkspace();
  const { user, assignment_summary, conversations, relations, lessons } = dashboard;
  const now = new Date();
  const today = dateInTimeZone(now.toISOString(), user.timezone);
  const todayLabel = new Intl.DateTimeFormat("ru-RU", {
    weekday: "long", day: "numeric", month: "long", timeZone: user.timezone,
  }).format(now);
  const upcoming = lessons
    .filter((lesson) => lesson.status === "scheduled" && new Date(lesson.ends_at) > now)
    .sort((first, second) => Date.parse(first.starts_at) - Date.parse(second.starts_at));
  const todayLessons = upcoming.filter((lesson) => dateInTimeZone(lesson.starts_at, user.timezone) === today);
  const nextLesson = upcoming[0];
  const schedule = todayLessons.slice(0, 3);
  const { review, review_total: reviewTotal } = assignment_summary;
  const chats = new Map(conversations.map((conversation) => [conversation.student_id, conversation]));
  const students = relations.filter((relation) => relation.status === "active");

  const [showAllStudents, setShowAllStudents] = useState(false);
  const [studentQuery, setStudentQuery] = useState("");
  const filteredStudents = students.filter(student => (chats.get(student.student_id)?.student_name ?? "Ученик")
    .toLocaleLowerCase("ru").includes(studentQuery.trim().toLocaleLowerCase("ru")));
  const visibleStudents = showAllStudents ? filteredStudents : students.slice(0, 4);

  const lessonChat = nextLesson && chats.get(nextLesson.student_id);
  const unreadConversation = conversations.find(conversation => (conversation.unread_count ?? 0) > 0);
  const work = (
    <>
    <div className="dashboard-primary">
      <LessonHero lesson={nextLesson} timezone={user.timezone} contact={lessonChat ? {
        label: "Написать ученику", name: lessonChat.student_name, href: `/messages?conversation=${lessonChat.id}`,
      } : undefined} />
      <section className={`panel ${styles.workspaceSection}`} aria-labelledby="teacher-schedule">
        <div className={styles.sectionHeader}>
          <div><h2 id="teacher-schedule">Сегодня</h2><p className={styles.dateLabel}>{todayLabel}</p></div>
          <Link className={styles.sectionLink} href={`/calendar?view=day&date=${today}`}>Календарь <Icon name="arrow" size={16} /></Link>
        </div>
        {schedule.length ? (
          <ul className={styles.rows}>
            {schedule.map((lesson) => (
              <li key={lesson.id}>
                <Link className={styles.scheduleRow} href={lessonHref(lesson, user.timezone)}>
                  <time dateTime={lesson.starts_at}>{formatTime(lesson.starts_at, user.timezone)}</time>
                  <span className={styles.rowCopy}>
                    <strong>{chats.get(lesson.student_id)?.student_name ?? lesson.title}</strong>
                    <small>{chats.has(lesson.student_id) ? lesson.title + " · " : ""}{Math.round((Date.parse(lesson.ends_at) - Date.parse(lesson.starts_at)) / 60000)} мин</small>
                  </span>
                  <Icon name="chevron" size={16} />
                </Link>
              </li>
            ))}
          </ul>
        ) : <p className={styles.empty}>На сегодня занятий нет.</p>}
      </section>
    </div>
    <TeacherDashboardSummary
      todayCount={todayLessons.length} reviewCount={reviewTotal} studentCount={students.length}
      today={today} latestUnread={unreadConversation} />
    <div className={`panel ${styles.workspace}`}>
      <section className={styles.workspaceSection} aria-labelledby="teacher-review">
        <div className={styles.sectionHeader}>
          <h2 id="teacher-review">На проверке{reviewTotal ? <span className={styles.count}>{reviewTotal}</span> : null}</h2>
          {review.length ? <Link className={styles.sectionLink} href="/tasks?status=submitted#review-assignments">Все работы <Icon name="arrow" size={16} /></Link> : null}
        </div>
        {review.length ? (
          <ul className={styles.rows}>
            {review.map((assignment) => (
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
    </>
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
      heading={<><h1>Добрый день, {user.display_name}!</h1><time dateTime={today}>{todayLabel}</time></>}
      actions={<>
        <a className="button secondary" href="#invite-student"><Icon name="user" size={18} />Новый ученик</a>
        {students.length > 0 && <Link className="button" href="/calendar?view=day&action=create"><Icon name="plus" size={18} />Новое занятие</Link>}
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
