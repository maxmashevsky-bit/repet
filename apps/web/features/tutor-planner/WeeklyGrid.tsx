"use client";

import { useRef, useState } from "react";
import type { PlanLesson, TutorPlan } from "../../shared/api/tutor-planner";
import { clock, days, money, planSummary, slots } from "./calculations";
import styles from "./WeeklyGrid.module.css";

type Props = {
  plan: TutorPlan;
  summary: ReturnType<typeof planSummary>;
  disabled: boolean;
  edit: (lesson: PlanLesson) => void;
  create: (day: number, minute: number) => void;
  move: (lesson: PlanLesson, day: number, minute: number) => Promise<boolean>;
};

export function WeeklyGrid({ plan, summary, disabled, edit, create, move }: Props) {
  const [activeDay, setActiveDay] = useState(1);
  const [target, setTarget] = useState("");
  const [message, setMessage] = useState("");
  const drag = useRef<{ lesson: PlanLesson; offset: number } | null>(null);
  const students = new Map(plan.students.map(s => [s.id, s.name]));
  const windows = new Set(plan.windows.map(w => w.weekday + "/" + w.start_minute));
  const cells = new Map<string, PlanLesson[]>();
  for (const lesson of summary.active) {
    for (let minute = Math.floor(lesson.start_minute / 30) * 30; minute < lesson.start_minute + lesson.duration; minute += 30) {
      const key = lesson.weekday + "/" + minute;
      const items = cells.get(key) ?? [];
      items.push(lesson);
      cells.set(key, items);
    }
  }
  function clearDrag() {
    drag.current = null;
    setTarget("");
  }
  async function drop(day: number, minute: number) {
    const source = drag.current;
    clearDrag();
    if (!source || disabled) return;
    const start = minute + source.offset;
    const lesson = source.lesson;
    if (start < 540 || start + lesson.duration > 1320) {
      setMessage("Выберите время, чтобы занятие целиком поместилось между 09:00 и 22:00.");
      return;
    }
    if (lesson.weekday === day && lesson.start_minute === start) return;
    if (await move(lesson, day, start)) {
      setMessage(`Занятие перенесено. ${days[day - 1]}, ${clock(start)}–${clock(start + lesson.duration)}.`);
    }
  }
  return <>
    <p className="planner-muted">Перетащите занятие на другое время или нажмите на него, чтобы изменить день, время и длительность.</p>
    <label className={styles.dayPicker}>День недели
      <select value={activeDay} onChange={e => setActiveDay(Number(e.target.value))}>
        {days.map((day, i) => <option key={day} value={i + 1}>{day}</option>)}
      </select>
    </label>
    <div role="status" aria-live="polite" className={styles.feedback}>{message}</div>
    <div className="planner-table-scroll">
      <table className={`planner-week ${styles.grid}`}>
        <caption className="sr-only">Типовая неделя с 09:00 до 22:00, время профиля</caption>
        <thead><tr><th>Время</th>{days.map((day, i) => <th key={day} data-hidden-mobile={i + 1 !== activeDay}>{day}</th>)}</tr></thead>
        <tbody>{slots.map(minute => <tr key={minute}><th scope="row">{clock(minute)}</th>{days.map((day, i) => {
          const weekday = i + 1;
          const key = weekday + "/" + minute;
          const lessons = cells.get(key) ?? [];
          const free = windows.has(key);
          const conflict = lessons.some(l => summary.conflictIDs.has(l.id));
          return <td key={day} data-hidden-mobile={weekday !== activeDay} data-target={target === key}
            className={conflict ? "is-conflict" : lessons.length ? "has-lesson" : free ? "is-free" : ""}
            onDragOver={event => {
              if (!drag.current || disabled) return;
              event.preventDefault();
              event.dataTransfer.dropEffect = "move";
              setTarget(key);
            }}
            onDrop={event => { if (drag.current) { event.preventDefault(); void drop(weekday, minute); } }}>
            {lessons.length ? lessons.map(lesson => <button key={lesson.id} type="button" draggable={!disabled} disabled={disabled}
              aria-label={`${students.get(lesson.student_id)}, ${day}, ${clock(lesson.start_minute)}–${clock(lesson.start_minute + lesson.duration)}, изменить занятие`}
              onDragStart={event => {
                drag.current = { lesson, offset: lesson.start_minute - minute };
                event.dataTransfer.effectAllowed = "move";
                event.dataTransfer.setData("text/plain", lesson.id);
                setMessage("");
              }}
              onDragEnd={clearDrag} onClick={() => edit(lesson)}>
              <strong>{students.get(lesson.student_id)}</strong><small>{clock(lesson.start_minute)}–{clock(lesson.start_minute + lesson.duration)}</small>
            </button>) : <button type="button" disabled={disabled} aria-label={`${day}, ${clock(minute)}, добавить занятие`}
              onClick={() => create(weekday, minute)}>{free ? "Свободно" : <span aria-hidden="true">·</span>}</button>}
          </td>;
        })}</tr>)}</tbody>
        <tfoot>{(["lessons", "hours", "revenue"] as const).map((field, index) =>
          <tr key={field}><th scope="row">{["Занятий", "Часов", "Выручка"][index]}</th>{summary.daily.map((day, i) => <td key={i} data-hidden-mobile={i + 1 !== activeDay}>
            {field === "revenue" ? money(day.revenue) : day[field].toLocaleString("ru-RU", { maximumFractionDigits: 2 })}
          </td>)}</tr>)}</tfoot>
      </table>
    </div>
  </>;
}
