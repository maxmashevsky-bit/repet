"use client";
import { Select } from "../ui/Select";


import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { FormEvent, useEffect,useRef,useState,type CSSProperties } from "react";
import { productApi } from "../../shared/api/client";
import { calendarApi } from "../../shared/api/calendar";
import type { Lesson } from "../../shared/api/types";
import { dateInTimeZone, formatDateTime, formatTime, timeInTimeZone, todayISO } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";
import { calendarPositions } from "./layout";
import { loadCalendarLessons } from "./load";
import { calendarRange, dateKey } from "./range";
import { LessonWorkflowPanel } from "./LessonWorkflowPanel";

type ViewMode = "day" | "week" | "month";
const modes: ViewMode[] = ["day", "week", "month"];
const weekdays = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

export function CalendarPage() {
  const { dashboard, refresh } = useWorkspace();
  const search = useSearchParams();
  const router = useRouter();
  const view = normalizeView(search.get("view"));
  const requestedDate = search.get("date") ?? todayISO(dashboard.user.timezone);
  const parsedDate = new Date(`${requestedDate}T12:00:00`);
  const date = Number.isNaN(parsedDate.getTime()) ? new Date() : parsedDate;
  const [showForm, setShowForm] = useState(false);
  const [relationID, setRelationID] = useState(dashboard.relations[0]?.id ?? "");
  const [title, setTitle] = useState("");
  const [startsAt, setStartsAt] = useState("");
  const [endsAt, setEndsAt] = useState("");
  const [error, setError] = useState("");
  const selectedID = search.get("lesson");
  const [reload, setReload] = useState(0);
  const [loaded, setLoaded] = useState<{ key: string; lessons: Lesson[]; hasMore: boolean; error: string } | null>(null);
  const scroll=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(view!=="month"&&scroll.current)scroll.current.scrollTop=8*56;},[view,requestedDate]);
  const firstDay = new Date(date.getFullYear(), date.getMonth(), 1);
  const gridStart = new Date(firstDay);
  gridStart.setDate(firstDay.getDate() - (firstDay.getDay() + 6) % 7);
  const monthDays = Array.from({ length: 42 }, (_, index) => {
    const day = new Date(gridStart);
    day.setDate(gridStart.getDate() + index);
    return day;
  });
  const monday = new Date(date);
  monday.setDate(date.getDate() - (date.getDay() + 6) % 7);
  const weekDays = Array.from({ length: 7 }, (_, index) => {
    const day = new Date(monday);
    day.setDate(monday.getDate() + index);
    return day;
  });
  const firstVisibleDay = view === "month" ? monthDays[0] : view === "week" ? weekDays[0] : date;
  const lastVisibleDay = view === "month" ? monthDays[41] : view === "week" ? weekDays[6] : date;
  const { from, to } = calendarRange(firstVisibleDay, lastVisibleDay, dashboard.user.timezone);
  const loadKey = `${dashboard.user.id}:${from}:${to}:${reload}`;
  const loading = loaded?.key !== loadKey;
  const loadError = !loading ? loaded?.error : "";
  const hasMore = !loading && loaded?.hasMore;
  useEffect(() => {
    const controller = new AbortController();
    loadCalendarLessons({ from, to }, calendarApi.lessons, controller.signal).then(
      result => { if (!controller.signal.aborted) setLoaded({ key: loadKey, ...result, error: "" }); },
      err => { if (!controller.signal.aborted) setLoaded({ key: loadKey, lessons: [], hasMore: false, error: err instanceof Error ? err.message : "Не удалось загрузить занятия" }); }
    );
    return () => controller.abort();
  }, [from, to, loadKey]);
  const visibleLessons = (loading ? [] : loaded?.lessons ?? []).filter((lesson) => {
    const lessonDate = dateInTimeZone(lesson.starts_at, dashboard.user.timezone);
    return lessonDate >= dateKey(firstVisibleDay) && lessonDate <= dateKey(lastVisibleDay);
  });
  const visibleSelected = visibleLessons.find(lesson => lesson.id === selectedID);
  const titleDate = new Intl.DateTimeFormat("ru-RU", view === "day" ? { day: "numeric", month: "long", year: "numeric" } : { month: "long", year: "numeric" }).format(date);
  const positions = calendarPositions(visibleLessons.map(lesson => {
    const start = timeInTimeZone(lesson.starts_at, dashboard.user.timezone);
    return { id: lesson.id, day: dateInTimeZone(lesson.starts_at, dashboard.user.timezone), start: start.hour * 60 + start.minute, duration: Math.max(0, (Date.parse(lesson.ends_at) - Date.parse(lesson.starts_at)) / 60000) };
  }));
  const weekTitle = `${new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short" }).format(weekDays[0])} – ${new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" }).format(weekDays[6])}`;

  function navigate(nextDate: Date, nextView = view) {
    router.push(`/calendar?view=${nextView}&date=${dateKey(nextDate)}`);
  }

  function selectLesson(lessonID?: string) {
    const query = new URLSearchParams({view, date: dateKey(date)});
    if (lessonID) query.set("lesson", lessonID);
    router.replace(`/calendar?${query}`, {scroll: false});
  }

  function updateLessonStatus(lessonID: string, status: Lesson["status"]) {
    setLoaded(previous => previous && {...previous, lessons: previous.lessons.map(lesson => lesson.id === lessonID ? {...lesson, status} : lesson)});
  }

  function shift(direction: number) {
    const next = new Date(date);
    if (view === "month") next.setMonth(next.getMonth() + direction);
    else next.setDate(next.getDate() + direction * (view === "week" ? 7 : 1));
    navigate(next);
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    try {
      const lesson = await productApi.createLesson({ relationID, title, startsAt: new Date(startsAt).toISOString(), endsAt: new Date(endsAt).toISOString() });
      await refresh();
      setReload(value => value + 1);
      setShowForm(false);
      setTitle("");
      navigate(new Date(`${dateInTimeZone(lesson.starts_at, dashboard.user.timezone)}T12:00:00`), "day");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось создать занятие");
    }
  }

  return (
    <section className="calendar-layout">
      <div className="page-title full page-title-action"><div><h1>Календарь</h1><p>Занятия и важные даты.</p></div>{dashboard.user.role === "tutor" ? <Link className="button secondary" href="/calendar/planner"><Icon name="chart" size={20} />Рабочий план</Link> : null}</div>
      <aside className="panel calendar-side">
        {dashboard.user.role === "tutor" ? <button className="terracotta add-event" type="button" onClick={() => setShowForm((value) => !value)}><Icon name="plus" />Добавить занятие</button> : null}
        {showForm ? <form className="form-stack" onSubmit={create}>
          <label>Ученик<Select value={relationID} onChange={(event) => setRelationID(event.target.value)} required>{dashboard.relations.map((relation) => <option key={relation.id} value={relation.id}>{dashboard.conversations.find((item) => item.student_id === relation.student_id)?.student_name ?? relation.student_id}</option>)}</Select></label>
          <label>Тема<input value={title} onChange={(event) => setTitle(event.target.value)} required /></label>
          <label>Начало (время устройства)<input type="datetime-local" value={startsAt} onChange={(event) => setStartsAt(event.target.value)} required /></label>
          <label>Конец (время устройства)<input type="datetime-local" value={endsAt} onChange={(event) => setEndsAt(event.target.value)} required /></label>
          {error ? <p className="field-error">{error}</p> : null}
          <button type="submit" disabled={!relationID}>Создать</button>
        </form> : null}
        <h2>{new Intl.DateTimeFormat("ru-RU", { month: "long", year: "numeric" }).format(date)}</h2>
        <div className="mini-calendar"><div className="mini-weekdays">{weekdays.map((day) => <b key={day}>{day}</b>)}</div>{monthDays.map((day) => day.getMonth() === date.getMonth() ? <button type="button" key={dateKey(day)} className={dateKey(day) === dateKey(date) ? "active" : ""} aria-label={new Intl.DateTimeFormat("ru-RU", { dateStyle: "full" }).format(day)} onClick={() => navigate(day, "day")}>{day.getDate()}</button> : <span key={dateKey(day)} aria-hidden="true" />)}</div>
      </aside>
      <section className="panel calendar-main" aria-busy={loading}>
        <div className="calendar-toolbar">
          <div className="date-navigation"><button type="button" className="secondary" onClick={() => navigate(new Date(`${todayISO(dashboard.user.timezone)}T12:00:00`))}>Сегодня</button><button type="button" className="icon-button" aria-label="Предыдущий период" onClick={() => shift(-1)}><Icon name="chevron" className="back" /></button><button type="button" className="icon-button" aria-label="Следующий период" onClick={() => shift(1)}><Icon name="chevron" /></button></div>
          <h2>{view === "week" ? weekTitle : titleDate}</h2>
          <div className="segmented">{modes.map((mode) => <button key={mode} type="button" className={view === mode ? "active" : ""} onClick={() => navigate(date, mode)}>{modeLabel(mode)}</button>)}</div>
        </div>
        {loading ? <p className="notice" role="status">Загрузка занятий…</p> : null}
        {loadError ? <div className="notice" role="alert"><p>{loadError}</p><button type="button" className="secondary" onClick={() => setReload(value => value + 1)}>Повторить</button></div> : null}
        {hasMore ? <p className="notice" role="status">Показаны первые 1000 занятий. Есть ещё занятия: выберите более короткий период.</p> : null}
        {visibleSelected ? <div className="notice">
          <strong>{visibleSelected.title}</strong><p>{formatDateTime(visibleSelected.starts_at, dashboard.user.timezone)} – {formatDateTime(visibleSelected.ends_at, dashboard.user.timezone)}</p>
          {dashboard.user.role === "tutor" ? <LessonWorkflowPanel key={visibleSelected.id} lessonID={visibleSelected.id} timezone={dashboard.user.timezone} onStatus={updateLessonStatus}/> : null}
          <button type="button" className="secondary" onClick={() => selectLesson()}>Закрыть</button>
        </div> : null}
        {view === "month" ? <div className="month-grid">{monthDays.map((day) => <div key={dateKey(day)} className="month-cell"><strong>{day.getDate()}</strong>{visibleLessons.filter((lesson) => dateInTimeZone(lesson.starts_at, dashboard.user.timezone) === dateKey(day)).map((lesson) => <button className="event-pill" type="button" key={lesson.id} onClick={() => selectLesson(lesson.id)}>{formatTime(lesson.starts_at, dashboard.user.timezone)} {lesson.title}</button>)}</div>)}</div> :
          <div className="calendar-scroll" ref={scroll}><div className={view === "week" ? "time-grid week" : "time-grid"} style={{"--calendar-days":view==="week"?7:1} as CSSProperties}>
            {view === "week" ? <div className="week-header"><span className="week-timezone">Время</span>{weekDays.map((day, index) => <button type="button" className={dateKey(day)===todayISO(dashboard.user.timezone)?"calendar-week-day is-today":"calendar-week-day"} key={dateKey(day)} onClick={()=>navigate(day,"day")} aria-label={new Intl.DateTimeFormat("ru-RU",{dateStyle:"full"}).format(day)}><span>{weekdays[index]}</span><strong>{day.getDate()}</strong></button>)}</div> : null}
            {Array.from({ length: 24 }, (_, hour) => <div key={hour} className="calendar-hour-row"><span className="hour">{String(hour).padStart(2,"0")}:00</span>{Array.from({length:view==="week"?7:1},(_,column)=><span key={column} className="calendar-hour-cell" aria-hidden="true"/>)}</div>)}
            {visibleLessons.map((lesson, index) => {
              const lessonDate = new Date(`${dateInTimeZone(lesson.starts_at, dashboard.user.timezone)}T12:00:00`);
              const dayIndex = (lessonDate.getDay() + 6) % 7;
              const start = timeInTimeZone(lesson.starts_at, dashboard.user.timezone);
              const top = (view === "week" ? 62 : 0) + start.hour * 56 + Math.round(start.minute / 60 * 56);
              const position = positions.get(lesson.id) ?? { lane: 0, lanes: 1, height: 48 };
              const columns = view === "week" ? 7 : 1, column = view === "week" ? dayIndex : 0;
              return <button key={lesson.id} className={`calendar-event tone-${index % 4}`} title={`${formatDateTime(lesson.starts_at, dashboard.user.timezone)} · ${lesson.title}`} style={{
                top, height: position.height,
                left: `calc(72px + (100% - 72px) * ${(column + position.lane / position.lanes) / columns} + 4px)`,
                width: `calc((100% - 72px) / ${columns * position.lanes} - 8px)`
              }} type="button" onClick={() => selectLesson(lesson.id)}><strong>{formatTime(lesson.starts_at, dashboard.user.timezone)} - {formatTime(lesson.ends_at, dashboard.user.timezone)}</strong><span>{lesson.title}</span></button>;
            })}
          </div></div>}
        {!loading && !loadError && !hasMore && visibleLessons.length === 0 ? <p className="empty">В этом периоде занятий нет.</p> : null}
      </section>
    </section>
  );
}

function normalizeView(value: string | null): ViewMode {
  return value === "day" || value === "month" ? value : "week";
}

function modeLabel(mode: ViewMode): string {
  return mode === "day" ? "День" : mode === "week" ? "Неделя" : "Месяц";
}
