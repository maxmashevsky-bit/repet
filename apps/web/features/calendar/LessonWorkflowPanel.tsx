"use client";

import {useEffect, useState, type FormEvent} from "react";
import Link from "next/link";
import {calendarApi, type LessonWorkflow, type LessonWorkflowUpdate} from "../../shared/api/calendar";
import {ApiError} from "../../shared/api/client";
import type { Lesson } from "../../shared/api/types";
import {formatDateTime} from "../../shared/lib/date";
import {EditorDialog} from "../material-library/EditorDialogs";
import styles from "./LessonCompletion.module.css";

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
  const [form, setForm] = useState<"reschedule" | "cancel" | "finish">();
  const [preview, setPreview] = useState<LessonWorkflow>();
  const [free, setFree] = useState(false);
  const amount = free ? 0 : (preview?.next_kopecks || preview?.tariff_kopecks || 0);
  const kind = !amount ? "free" : preview?.next_kopecks ? "paid" : "awaiting";
  const debtBlocked = kind === "awaiting" && ((preview?.unpaid ?? 0) > 0 || (preview?.balance ?? 0) < 0);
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

  useEffect(() => {
    if (form !== "finish") return;
    const controller = new AbortController();
    calendarApi.workflow(lessonID, controller.signal).then(current => {
      if (controller.signal.aborted) return;
      if (current.status !== "scheduled" || !current.started_at || current.revision !== workflow?.revision) {
        setError("Состояние занятия изменилось. Закройте окно и обновите данные.");
        return;
      }
      setPreview(current);
    }).catch(() => {
      if (!controller.signal.aborted) setError("Не удалось получить расчёт. Закройте окно и попробуйте снова.");
    });
    return () => controller.abort();
  }, [form, lessonID, workflow?.revision]);

  async function update(change: LessonWorkflowUpdate) {
    if (!workflow || busy) return;
    setBusy(true);
    setError("");
    try {
      const next = await calendarApi.updateWorkflow(lessonID, workflow.revision, change);
      setWorkflow(next);
      if (change.action === "topic") setTopic(next.topic);
      if (change.action === "reschedule" || change.action === "cancel" || change.action === "finish") setForm(undefined);
      onUpdate(lessonID, next);
    } catch (err) {
      if (change.action === "finish") setPreview(undefined);
      setError(err instanceof ApiError && err.code === "lesson_debt_limit" ? "Можно оставить неоплаченным только одно занятие. Сначала погасите долг." : err instanceof ApiError && err.status === 409 ? "Занятие или баланс изменились. Обновите состояние и проверьте расчёт." : "Не удалось обновить занятие.");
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
    {error && form !== "finish" ? <div role="alert"><p>{error}</p><button type="button" className="secondary" onClick={() => {
      setWorkflow(undefined);
      setError("");
      setForm(undefined);
      setReload(count => count + 1);
    }}>Обновить состояние</button></div> : null}
    {!workflow && !error ? <p role="status">Загружаем состояние занятия…</p> : null}
    {workflow?.status === "scheduled" ? <div>
      {workflow.started_at ? <p>Начато {formatDateTime(workflow.started_at, timezone)}</p> : null}
      <button type="button" disabled={busy || Boolean(form)} onClick={() => {
        if (workflow.started_at) {
          setPreview(undefined);
          setFree(false);
          setError("");
          setForm("finish");
        } else {
          void update({action:"start"});
        }
      }}>
        {workflow.started_at ? "Завершить занятие" : "Начать занятие"}
      </button>
    </div> : null}
    {form === "finish" && workflow?.status === "scheduled" ? <EditorDialog title="Завершить занятие?" busy={busy} close={() => setForm(undefined)}>
      <p className="muted">{formatDateTime(lesson.starts_at, timezone)}</p>
      <p><strong>{lesson.title}</strong></p>
      {!preview && !error && <p role="status">Загружаем расчёт…</p>}
      {preview && <>
        <dl className={styles.balancePreview}>
          <div><dt>Текущий баланс</dt><dd>{preview.balance} зан.</dd></div>
          <div><dt>{kind === "awaiting" ? "К оплате" : "Списание"}</dt><dd>{rub(amount)}</dd></div>
          <div><dt>Останется</dt><dd>{preview.balance - (kind === "paid" ? 1 : 0)} зан.</dd></div>
        </dl>
        {kind === "awaiting" && <p>{debtBlocked ? "Одно занятие уже ожидает оплаты. Чтобы провести ещё одно платное занятие, сначала погасите долг." : "Пакет исчерпан. Урок будет ожидать оплаты."}</p>}
        {!preview.next_kopecks && !preview.tariff_kopecks && <p>Тариф не установлен. Для платного занятия сначала задайте цену.</p>}
        <label><input type="checkbox" checked={free} disabled={busy} onChange={event=>setFree(event.target.checked)}/> Бесплатное занятие</label>
      </>}
      {error && <p className="field-error" role="alert">{error}</p>}
      <div className="material-dialog-actions">
        <button type="button" className="secondary" disabled={busy} onClick={() => setForm(undefined)}>Отмена</button>
        <button type="button" disabled={busy || !preview || debtBlocked || (!amount && !free)} onClick={() => preview && void update({
          action:"finish", free, expected_kind:kind, expected_kopecks:amount, expected_balance:preview.balance,
        })}>
          {kind === "paid" ? "Завершить и списать" : kind === "awaiting" ? "Завершить с долгом" : "Завершить бесплатно"}
        </button>
      </div>
    </EditorDialog> : null}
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
      {workflow.charge && <p>{workflow.charge==="paid"?"Списано за урок":workflow.charge==="awaiting"?"Ожидает оплаты":"Без списания"} · {rub(workflow.amount_kopecks)}</p>}
      {workflow.homework_skipped ? <p>Занятие без домашнего задания.</p> : workflow.homework_sent_at ? <p>Домашнее задание отмечено как отправленное.</p> : <>
        {workflow.homework_due_at ? <p>Напоминание преподавателю выдать ДЗ {formatDateTime(workflow.homework_due_at, timezone)}</p> : null}
        <div className="actions">
          <Link className="button" href={`/tasks?fromLesson=${lesson.id}&student=${lesson.student_id}#create-assignment`}>Выдать ДЗ</Link>
          <button type="button" className="secondary" disabled={busy} onClick={()=>{if(window.confirm("Оставить урок без домашнего задания?"))void update({action:"homework_none"})}}>Без ДЗ</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void update({action: "homework_sent"})}>ДЗ отправлено вне сайта</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void update({action: "homework_later"})}>Напомнить через 30 минут</button>
        </div>
      </>}
    </div> : null}
  </div>;
}

const rub=(n:number)=>new Intl.NumberFormat("ru-RU",{style:"currency",currency:"RUB"}).format(n/100);
