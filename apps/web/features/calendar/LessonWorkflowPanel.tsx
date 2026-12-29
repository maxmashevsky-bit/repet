"use client";

import {useEffect, useState, type FormEvent} from "react";
import {calendarApi, type LessonWorkflow, type LessonWorkflowUpdate} from "../../shared/api/calendar";
import {ApiError} from "../../shared/api/client";
import type { Lesson } from "../../shared/api/types";
import {formatDateTime} from "../../shared/lib/date";

function dateTimeInput(value: string) {
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
}

export function LessonWorkflowPanel({lesson, timezone, onUpdate}: {
  lesson: Lesson;
  timezone: string;
  onUpdate: (lessonID: string, workflow: LessonWorkflow) => void;
}) {
  const lessonID = lesson.id;
  const [workflow, setWorkflow] = useState<LessonWorkflow>();
  const [topic, setTopic] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [form, setForm] = useState<"reschedule" | "cancel">();
  const [dateError, setDateError] = useState("");
  const [reload, setReload] = useState(0);
  const canEditSchedule = workflow?.status === "scheduled" && !workflow.started_at && Boolean(workflow.scheduled_start_at && workflow.scheduled_end_at);

  useEffect(() => {
    const controller = new AbortController();
    calendarApi.workflow(lessonID, controller.signal).then(current => {
      if (controller.signal.aborted) return;
      setWorkflow(current);
      setTopic(current.topic);
    }).catch(() => {
      if (!controller.signal.aborted) setError("Не удалось загрузить состояние занятия.");
    });
    return () => controller.abort();
  }, [lessonID, reload]);

  async function update(change: LessonWorkflowUpdate) {
    if (!workflow || busy) return;
    setBusy(true);
    setError("");
    try {
      const next = await calendarApi.updateWorkflow(lessonID, workflow.revision, change);
      setWorkflow(next);
      if (change.action === "topic") setTopic(next.topic);
      if (change.action === "reschedule" || change.action === "cancel") setForm(undefined);
      onUpdate(lessonID, next);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409 ? "Занятие уже изменилось. Загрузите актуальное состояние." : "Не удалось обновить занятие.");
    } finally {
      setBusy(false);
    }
  }

  function reschedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    const start = new Date(String(values.get("start")));
    const end = new Date(String(values.get("end")));
    if (!Number.isFinite(start.getTime()) || !Number.isFinite(end.getTime()) || end <= start) {
      setDateError("Укажите время окончания позже начала занятия.");
      return;
    }
    setDateError("");
    void update({ action: "reschedule", starts_at: start.toISOString(), ends_at: end.toISOString() });
  }

  return <div className="calendar-workflow">
    {error ? <div role="alert"><p>{error}</p><button type="button" className="secondary" onClick={() => {
      setWorkflow(undefined);
      setError("");
      setForm(undefined);
      setReload(count => count + 1);
    }}>Обновить состояние</button></div> : null}
    {!workflow && !error ? <p role="status">Загружаем состояние занятия…</p> : null}
    {workflow?.status === "scheduled" ? <div>
      {workflow.started_at ? <p>Начато {formatDateTime(workflow.started_at, timezone)}</p> : null}
      <button type="button" disabled={busy || Boolean(form)} onClick={() => void update({ action: workflow.started_at ? "finish" : "start" })}>
        {workflow.started_at ? "Завершить занятие" : "Начать занятие"}
      </button>
    </div> : null}
    {canEditSchedule && !form ? <div className="actions">
      <button type="button" className="secondary" disabled={busy} onClick={() => setForm("reschedule")}>Перенести занятие</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => setForm("cancel")}>Отменить занятие</button>
    </div> : null}
    {canEditSchedule && form === "reschedule" ? <form className="form-stack" onSubmit={reschedule}>
      <label>Начало (время устройства)<input type="datetime-local" name="start" defaultValue={dateTimeInput(workflow?.scheduled_start_at ?? lesson.starts_at)} required disabled={busy}/></label>
      <label>Конец (время устройства)<input type="datetime-local" name="end" defaultValue={dateTimeInput(workflow?.scheduled_end_at ?? lesson.ends_at)} required disabled={busy}/></label>
      {dateError ? <p className="field-error" role="alert">{dateError}</p> : null}
      <div className="actions">
        <button type="submit" disabled={busy}>Сохранить новое время</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => { setForm(undefined); setDateError(""); }}>Назад</button>
      </div>
    </form> : null}
    {canEditSchedule && form === "cancel" ? <div className="form-stack">
      <p>Отменить это занятие?</p>
      <div className="actions">
        <button type="button" disabled={busy} onClick={() => void update({ action: "cancel" })}>Подтвердить отмену</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => setForm(undefined)}>Назад</button>
      </div>
    </div> : null}
    {workflow?.started_at && workflow.status !== "cancelled" ? <form className="form-stack" onSubmit={event => {event.preventDefault(); void update({action: "topic", topic: topic.trim()});}}>
      <label>Тема занятия<input value={topic} onChange={event => setTopic(event.target.value)} maxLength={500} required disabled={busy}/></label>
      <div><button type="submit" className="secondary" disabled={busy || !topic.trim() || topic.trim() === workflow.topic}>Сохранить тему</button></div>
    </form> : null}
    {workflow?.finished_at ? <div>
      <p>Завершено {formatDateTime(workflow.finished_at, timezone)}</p>
      {workflow.homework_sent_at ? <p>Домашнее задание отмечено как отправленное.</p> : <>
        {workflow.homework_due_at ? <p>Напоминание преподавателю выдать ДЗ {formatDateTime(workflow.homework_due_at, timezone)}</p> : null}
        <div className="actions">
          <button type="button" disabled={busy} onClick={() => void update({action: "homework_sent"})}>Отметить отправку ДЗ</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void update({action: "homework_later"})}>Напомнить через 30 минут</button>
        </div>
      </>}
    </div> : null}
  </div>;
}
