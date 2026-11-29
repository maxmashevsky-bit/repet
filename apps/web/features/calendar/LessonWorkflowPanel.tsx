"use client";

import {useEffect, useState} from "react";
import {calendarApi, type LessonWorkflow, type LessonWorkflowAction} from "../../shared/api/calendar";
import {ApiError} from "../../shared/api/client";
import {formatDateTime} from "../../shared/lib/date";

export function LessonWorkflowPanel({lessonID, timezone, onStatus}: {
  lessonID: string;
  timezone: string;
  onStatus: (lessonID: string, status: LessonWorkflow["status"]) => void;
}) {
  const [workflow, setWorkflow] = useState<LessonWorkflow>();
  const [topic, setTopic] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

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

  async function update(action: LessonWorkflowAction) {
    if (!workflow || busy) return;
    setBusy(true);
    setError("");
    try {
      const next = await calendarApi.updateWorkflow(lessonID, action, workflow.revision, action === "topic" ? topic.trim() : undefined);
      setWorkflow(next);
      if (action === "topic") setTopic(next.topic);
      onStatus(lessonID, next.status);
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409 ? "Занятие уже изменилось. Загрузите актуальное состояние." : "Не удалось обновить занятие.");
    } finally {
      setBusy(false);
    }
  }

  return <div className="calendar-workflow">
    {error ? <div role="alert"><p>{error}</p><button type="button" className="secondary" onClick={() => {
      setWorkflow(undefined);
      setError("");
      setReload(count => count + 1);
    }}>Обновить состояние</button></div> : null}
    {!workflow && !error ? <p role="status">Загружаем состояние занятия…</p> : null}
    {workflow?.status === "scheduled" ? <div>
      {workflow.started_at ? <p>Начато {formatDateTime(workflow.started_at, timezone)}</p> : null}
      <button type="button" disabled={busy} onClick={() => void update(workflow.started_at ? "finish" : "start")}>
        {workflow.started_at ? "Завершить занятие" : "Начать занятие"}
      </button>
    </div> : null}
    {workflow?.started_at && workflow.status !== "cancelled" ? <form className="form-stack" onSubmit={event => {event.preventDefault(); void update("topic");}}>
      <label>Тема занятия<input value={topic} onChange={event => setTopic(event.target.value)} maxLength={500} required disabled={busy}/></label>
      <div><button type="submit" className="secondary" disabled={busy || !topic.trim() || topic.trim() === workflow.topic}>Сохранить тему</button></div>
    </form> : null}
    {workflow?.finished_at ? <div>
      <p>Завершено {formatDateTime(workflow.finished_at, timezone)}</p>
      {workflow.homework_sent_at ? <p>Домашнее задание отмечено как отправленное.</p> : <>
        {workflow.homework_due_at ? <p>Напоминание об отправке ДЗ {formatDateTime(workflow.homework_due_at, timezone)}</p> : null}
        <div className="actions">
          <button type="button" disabled={busy} onClick={() => void update("homework_sent")}>Отметить отправку ДЗ</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void update("homework_later")}>Напомнить через 30 минут</button>
        </div>
      </>}
    </div> : null}
  </div>;
}
