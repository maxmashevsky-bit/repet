"use client";
import Link from "next/link";
import {useState,type FormEvent} from "react";
import {ApiError,productApi} from "../../shared/api/client";
import type {Assignment} from "../../shared/api/types";
import {formatDateTime} from "../../shared/lib/date";
import {useWorkspace} from "../app-shell/AppShell";
import {LibraryError} from "../material-library/LibraryUI";
import {TaskSectionNav} from "./TaskSectionNav";
import {useAssignmentAnswer} from "./use-assignment-answer";

export function TextAssignmentPage({assignment:a,changed}:{assignment:Assignment;changed:()=>void}){
 const{dashboard,refresh}=useWorkspace(),teacher=dashboard.user.role==="tutor";
 const response=useAssignmentAnswer(a,dashboard.user.role==="student"?dashboard.user.id:null);
 const[score,setScore]=useState(a.score??0),[feedback,setFeedback]=useState(a.feedback),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(null);
 const[reviewed,setReviewed]=useState(a),[stale,setStale]=useState(false);
 async function act(revision=false){if(busy||stale)return;setBusy(true);setError(null);try{setReviewed(await productApi.gradeAssignment(reviewed.id,score,feedback,revision,reviewed.submission_revision));changed();await refresh();}catch(e){if(e instanceof ApiError&&e.status===409){setStale(true);setError(new Error("Ответ ученика изменён. Перечитайте его перед проверкой."));}else setError(e);}finally{setBusy(false);}}
 async function submit(e:FormEvent){e.preventDefault();if(await response.submit()){changed();await refresh();}}
 async function reread(){if(busy)return;setBusy(true);setError(null);try{const current=await productApi.assignment(reviewed.id);setReviewed(current);setScore(current.score??0);setFeedback(current.feedback);setStale(false);changed();await refresh();}catch(e){setError(e);}finally{setBusy(false);}}
 return <section className="text-assignment-page"><TaskSectionNav/><Link className="inline-link material-back" href="/tasks">Все задания</Link><header className="material-page-heading"><div><p className="material-kicker">{teacher?a.student_name:"Домашнее задание"}</p><h1>{a.title}</h1><p>Сдать до {formatDateTime(a.due_at,dashboard.user.timezone)}</p></div></header><p className="material-prose">{a.body}</p>{error?<LibraryError error={error}/>:null}
 {teacher?<section className="form-stack"><h2>Ответ ученика</h2><p className="material-prose">{reviewed.answer||"Ученик ещё не отправил работу."}</p>{reviewed.status==="submitted"?<form className="form-stack" onSubmit={(e:FormEvent)=>{e.preventDefault();void act();}}><label>Баллы<input type="number" required min={0} max={reviewed.max_score} disabled={busy} value={score} onChange={e=>setScore(Number(e.target.value))}/></label><label>Комментарий преподавателя<textarea maxLength={4000} disabled={busy} value={feedback} onChange={e=>setFeedback(e.target.value)}/></label><div className="actions"><button type="submit" disabled={busy||stale}>Принять</button><button type="button" className="secondary" disabled={busy||stale} onClick={()=>void act(true)}>На исправление</button></div></form>:null}<button type="button" className="secondary" disabled={busy} onClick={()=>void reread()}>Перечитать ответ</button></section>:<form className="form-stack" onSubmit={submit}>
  <label>Ответ<textarea rows={6} maxLength={8000} disabled={!response.editable} required value={response.answer} onChange={e=>response.change(e.target.value)}/></label>
  {response.warning?<p className="field-error" role="status">{response.warning}</p>:null}
  {response.error?<LibraryError error={response.error}/>:null}
  {!response.sent&&["assigned","revision"].includes(a.status)?<button type="submit" disabled={!response.editable||!response.answer.trim()}>Отправить на проверку</button>:<p className="notice">{a.status==="done"?"Проверено преподавателем":a.status==="archived"?"Работа в архиве":"Работа отправлена преподавателю"}</p>}
 </form>}
 {a.feedback?<p className="notice">Комментарий преподавателя: {a.feedback}</p>:null}{a.score!==undefined?<p className="notice">Оценка: {a.score} / {a.max_score}</p>:null}</section>;
}
