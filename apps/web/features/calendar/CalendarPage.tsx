"use client";
import { Select } from "../ui/Select";


import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { FormEvent, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { productApi } from "../../shared/api/client";
import { calendarApi, type LessonWorkflow } from "../../shared/api/calendar";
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

const monthHeading = new Intl.DateTimeFormat("ru-RU", { month: "long", year: "numeric" });
const dayHeading = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "long", year: "numeric" });
const weekStartHeading = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short" });
const weekEndHeading = new Intl.DateTimeFormat("ru-RU", { day: "numeric", month: "short", year: "numeric" });
const dayLabel = new Intl.DateTimeFormat("ru-RU", { dateStyle: "full" });

export function CalendarPage() {
  const { dashboard, refresh } = useWorkspace();
  const search = useSearchParams();
  const router = useRouter();
  const view = normalizeView(search.get("view"));
  const timezone = dashboard.user.timezone;
  const today = todayISO(timezone);
  const requestedDate = search.get("date") ?? today;
  const teacher = dashboard.user.role === "tutor";
  const relations = dashboard.relations.filter(relation => relation.status === "active");
  const showForm = teacher && relations.length > 0 && search.get("action") === "create";
  const [draftRelation, setRelationID] = useState("");
  const relationID = relations.some(relation => relation.id === draftRelation) ? draftRelation : relations[0]?.id ?? "";
  const [title, setTitle] = useState("");
  const [startsAt, setStartsAt] = useState("");
  const [endsAt, setEndsAt] = useState("");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const savingGate = useRef(false);
  const selectedID = search.get("lesson");
  const [reload, setReload] = useState(0);
  const [loaded, setLoaded] = useState<{ key: string; lessons: Lesson[]; hasMore: boolean; error: string } | null>(null);
  const scroll=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(view!=="month"&&scroll.current)scroll.current.scrollTop=8*56;},[view,requestedDate]);
  const { date, monthDays, weekDays, firstKey, lastKey, from, to } = useMemo(() => {
    const parsedDate = new Date(`${requestedDate}T12:00:00`);
    const date = !Number.isNaN(parsedDate.getTime()) && dateKey(parsedDate) === requestedDate ? parsedDate : new Date(`${today}T12:00:00`);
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
    return { date, monthDays, weekDays, firstKey: dateKey(firstVisibleDay), lastKey: dateKey(lastVisibleDay),
      ...calendarRange(firstVisibleDay, lastVisibleDay, timezone) };
  }, [requestedDate, today, view, timezone]);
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
  const lessons = loading ? undefined : loaded?.lessons;
  const { visibleLessons, monthLessons, positions } = useMemo(() => {
    const visibleLessons: { lesson: Lesson; day: string; start?: ReturnType<typeof timeInTimeZone> }[] = [];
    const monthLessons = new Map<string, { lesson: Lesson; label: string }[]>();
    const slots: Parameters<typeof calendarPositions>[0] = [];
    for (const lesson of lessons ?? []) {
      const day = dateInTimeZone(lesson.starts_at, timezone);
      if (day < firstKey || day > lastKey) continue;
      if (view === "month") {
        visibleLessons.push({ lesson, day });
        const entry = { lesson, label: formatTime(lesson.starts_at, timezone) };
        const group = monthLessons.get(day);
        if (group) group.push(entry);
        else monthLessons.set(day, [entry]);
      } else {
        const start = timeInTimeZone(lesson.starts_at, timezone);
        visibleLessons.push({ lesson, day, start });
        slots.push({ id: lesson.id, day, start: start.hour * 60 + start.minute, duration: Math.max(0, (Date.parse(lesson.ends_at) - Date.parse(lesson.starts_at)) / 60000) });
      }
    }
    return { visibleLessons, monthLessons, positions: view === "month" ? null : calendarPositions(slots) };
  }, [lessons, firstKey, lastKey, timezone, view]);
  const visibleSelected = visibleLessons.find(({ lesson }) => lesson.id === selectedID)?.lesson;
  const titleDate = view === "week" ? `${weekStartHeading.format(weekDays[0])} – ${weekEndHeading.format(weekDays[6])}` :
    (view === "day" ? dayHeading : monthHeading).format(date);

  function navigate(nextDate: Date, nextView = view, lessonID?: string) {
    const query = new URLSearchParams({view: nextView, date: dateKey(nextDate)});
    if (lessonID) query.set("lesson", lessonID);
    router.push(`/calendar?${query}`);
  }

  function toggleForm() {
    const query = new URLSearchParams(search.toString());
    if (showForm) query.delete("action");
    else query.set("action", "create");
    router.replace(`/calendar?${query}`, {scroll: false});
  }

  function selectLesson(lessonID?: string) {
    const query = new URLSearchParams({view, date: dateKey(date)});
    if (lessonID) query.set("lesson", lessonID);
    router.replace(`/calendar?${query}`, {scroll: false});
  }

  function updateLesson(lessonID: string, workflow: LessonWorkflow) {
    setLoaded(previous => previous && {...previous, lessons: previous.lessons.map(lesson => lesson.id === lessonID ? {
      ...lesson,
      status: workflow.status,
      starts_at: workflow.scheduled_start_at ?? lesson.starts_at,
      ends_at: workflow.scheduled_end_at ?? lesson.ends_at
    } : lesson)});
    if (!visibleSelected || visibleSelected.id !== lessonID) return;
    const start = workflow.scheduled_start_at ?? visibleSelected.starts_at;
    const end = workflow.scheduled_end_at ?? visibleSelected.ends_at;
    const day = dateInTimeZone(start, timezone);
    if (day !== dateInTimeZone(visibleSelected.starts_at, timezone)) navigate(new Date(`${day}T12:00:00`), "day", lessonID);
    if (workflow.status === "cancelled" || start !== visibleSelected.starts_at || end !== visibleSelected.ends_at) {
      void refresh("lessons", "notifications");
    }
  }

  function shift(direction: number) {
    const next = new Date(date);
    if (view === "month") {
      const day = next.getDate();
      next.setDate(1);
      next.setMonth(next.getMonth() + direction);
      const monthEnd = new Date(next);
      monthEnd.setMonth(monthEnd.getMonth() + 1, 0);
      next.setDate(Math.min(day, monthEnd.getDate()));
    } else next.setDate(next.getDate() + direction * (view === "week" ? 7 : 1));
    navigate(next);
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (savingGate.current) return;
    const start = new Date(startsAt), end = new Date(endsAt);
    if (!Number.isFinite(start.getTime()) || !Number.isFinite(end.getTime()) || end <= start) {
      setError("Укажите время окончания позже начала занятия.");
      return;
    }
    savingGate.current = true;
    setSaving(true);
    setError("");
    try {
      const lesson = await productApi.createLesson({relationID, title, startsAt: start.toISOString(), endsAt: end.toISOString()});
      await refresh("lessons", "notifications");
      setReload(value => value + 1);
      setTitle("");
      setStartsAt("");
      setEndsAt("");
      navigate(new Date(`${dateInTimeZone(lesson.starts_at, dashboard.user.timezone)}T12:00:00`), "day", lesson.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось создать занятие");
    } finally {
      savingGate.current = false;
      setSaving(false);
    }
  }

  return (
    <section className="calendar-layout">
      <div className="page-title full page-title-action"><div><h1>Календарь</h1><p>Занятия и важные даты.</p></div>{dashboard.user.role === "tutor" ? <Link className="button secondary" href="/calendar/planner"><Icon name="chart" size={20} />Рабочий план</Link> : null}</div>
      <aside className="panel calendar-side">
        {teacher && relations.length > 0 ? <button className="terracotta add-event" type="button" aria-expanded={showForm} aria-controls={showForm ? "calendar-lesson-form" : undefined} disabled={saving} onClick={toggleForm}><Icon name={showForm ? "close" : "plus"} />{showForm ? "Закрыть форму" : "Добавить занятие"}</button> : null}
        {teacher && relations.length === 0 ? <Link className="inline-link" href="/dashboard#invite-student">Пригласить ученика</Link> : null}
        {showForm ? <form id="calendar-lesson-form" className="form-stack" onSubmit={create} aria-busy={saving}>
          <label>Ученик<Select value={relationID} onChange={(event) => setRelationID(event.target.value)} required>{relations.map((relation) => <option key={relation.id} value={relation.id}>{dashboard.conversations.find((item) => item.student_id === relation.student_id)?.student_name ?? "Ученик"}</option>)}</Select></label>
          <label>Тема<input value={title} onChange={(event) => setTitle(event.target.value)} required /></label>
          <label>Начало (время устройства)<input type="datetime-local" value={startsAt} onChange={(event) => setStartsAt(event.target.value)} required /></label>
          <label>Конец (время устройства)<input type="datetime-local" value={endsAt} onChange={(event) => setEndsAt(event.target.value)} required /></label>
          {error ? <p className="field-error" role="alert">{error}</p> : null}
          <button type="submit" disabled={!relationID || saving}>{saving ? "Создаём занятие…" : "Создать"}</button>
        </form> : null}
        <h2>{monthHeading.format(date)}</h2>
        <div className="mini-calendar"><div className="mini-weekdays">{weekdays.map((day) => <b key={day}>{day}</b>)}</div>{monthDays.map((day) => day.getMonth() === date.getMonth() ? <button type="button" key={dateKey(day)} className={dateKey(day) === dateKey(date) ? "active" : ""} aria-label={dayLabel.format(day)} onClick={() => navigate(day, "day")}>{day.getDate()}</button> : <span key={dateKey(day)} aria-hidden="true" />)}</div>
      </aside>
      <section className="panel calendar-main" aria-busy={loading}>
        <div className="calendar-toolbar">
          <div className="date-navigation"><button type="button" className="secondary" onClick={() => navigate(new Date(`${todayISO(dashboard.user.timezone)}T12:00:00`))}>Сегодня</button><button type="button" className="icon-button" aria-label="Предыдущий период" onClick={() => shift(-1)}><Icon name="chevron" className="back" /></button><button type="button" className="icon-button" aria-label="Следующий период" onClick={() => shift(1)}><Icon name="chevron" /></button></div>
          <h2>{titleDate}</h2>
          <div className="segmented" role="group" aria-label="Вид календаря">{modes.map((mode) => <button key={mode} type="button" aria-pressed={view === mode} className={view === mode ? "active" : ""} onClick={() => navigate(date, mode)}>{modeLabel(mode)}</button>)}</div>
        </div>
        {loading ? <p className="notice" role="status">Загрузка занятий…</p> : null}
        {loadError ? <div className="notice" role="alert"><p>{loadError}</p><button type="button" className="secondary" onClick={() => setReload(value => value + 1)}>Повторить</button></div> : null}
        {hasMore ? <p className="notice" role="status">Показаны первые 1000 занятий. Есть ещё занятия: выберите более короткий период.</p> : null}
        {visibleSelected ? <section className="notice calendar-selection" aria-label="Выбранное занятие">
          <strong>{visibleSelected.title}</strong><p>{formatDateTime(visibleSelected.starts_at, dashboard.user.timezone)} – {formatDateTime(visibleSelected.ends_at, dashboard.user.timezone)}</p>
          {visibleSelected.status === "cancelled" ? <p role="status">Занятие отменено</p> : null}
          {dashboard.user.role === "tutor" ? <LessonWorkflowPanel key={visibleSelected.id} lesson={visibleSelected} timezone={dashboard.user.timezone} onUpdate={updateLesson}/> : null}
          <button type="button" className="secondary" onClick={() => selectLesson()}>Закрыть</button>
        </section> : null}
        {selectedID && !visibleSelected && !loading && !loadError && !hasMore ? <p className="notice" role="status">Занятие недоступно в этом периоде.</p> : null}
        {view === "month" ? <div className="month-grid">{monthDays.map((day) => <div key={dateKey(day)} className="month-cell"><strong>{day.getDate()}</strong>{monthLessons.get(dateKey(day))?.map(({lesson, label}) => <button className="event-pill" type="button" key={lesson.id} onClick={() => selectLesson(lesson.id)}>{label} {lesson.title}</button>)}</div>)}</div> :
          <div className="calendar-scroll" ref={scroll}><div className={view === "week" ? "time-grid week" : "time-grid"} style={{"--calendar-days":view==="week"?7:1} as CSSProperties}>
            {view === "week" ? <div className="week-header"><span className="week-timezone">Время</span>{weekDays.map((day, index) => <button type="button" className={dateKey(day)===today?"calendar-week-day is-today":"calendar-week-day"} key={dateKey(day)} onClick={()=>navigate(day,"day")} aria-label={dayLabel.format(day)}><span>{weekdays[index]}</span><strong>{day.getDate()}</strong></button>)}</div> : null}
            {Array.from({ length: 24 }, (_, hour) => <div key={hour} className="calendar-hour-row"><span className="hour">{String(hour).padStart(2,"0")}:00</span>{Array.from({length:view==="week"?7:1},(_,column)=><span key={column} className="calendar-hour-cell" aria-hidden="true"/>)}</div>)}
            {visibleLessons.map(({lesson, day, start}, index) => {
              if (!start) return null;
              const dayIndex = view === "week" ? weekDays.findIndex(candidate => dateKey(candidate) === day) : 0;
              const top = (view === "week" ? 62 : 0) + start.hour * 56 + Math.round(start.minute / 60 * 56);
              const position = positions?.get(lesson.id) ?? { lane: 0, lanes: 1, height: 48 };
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
