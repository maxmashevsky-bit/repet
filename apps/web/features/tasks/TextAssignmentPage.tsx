"use client";
import Link from "next/link";
import type {FormEvent} from "react";
import type {Assignment} from "../../shared/api/types";
import {formatDateTime} from "../../shared/lib/date";
import {useWorkspace} from "../app-shell/AppShell";
import {LibraryError} from "../material-library/LibraryUI";
import {TaskSectionNav} from "./TaskSectionNav";
import { AssignmentFileLinks, AssignmentFilePicker } from "./AssignmentFiles";
import { AssignmentReview } from "./AssignmentReview";
import {useAssignmentAnswer} from "./use-assignment-answer";

export function TextAssignmentPage({assignment:a,changed}:{assignment:Assignment;changed:()=>void}){
 const{dashboard,refresh}=useWorkspace(),teacher=dashboard.user.role==="tutor";
 const response=useAssignmentAnswer(a,dashboard.user.role==="student"?dashboard.user.id:null);
 const canEdit=!a.read_only&&["assigned","revision"].includes(a.status);
 async function submit(e:FormEvent){e.preventDefault();if(await response.submit()){changed();await refresh("notifications");}}
 return <section className="text-assignment-page"><TaskSectionNav/><Link className="inline-link material-back" href="/tasks">Все задания</Link><header className="material-page-heading"><div><p className="material-kicker">{teacher?a.student_name:"Домашнее задание"}</p><h1>{a.title}</h1><p>Сдать до {formatDateTime(a.due_at,dashboard.user.timezone)}</p></div></header><p className="material-prose">{a.body}</p><AssignmentFileLinks assignment={a} purpose="condition"/>
 {a.read_only?<p className="notice">Учебная связь неактивна. Задание доступно для просмотра.</p>:null}
 {teacher?<AssignmentReview assignment={a} changed={changed}/>:<form className="form-stack" onSubmit={submit}>
  <label>Ответ<textarea rows={6} maxLength={8000} readOnly={a.read_only} disabled={!a.read_only&&!response.editable} value={a.read_only?a.answer:response.answer} onChange={e=>response.change(e.target.value)}/></label>
  <AssignmentFileLinks assignment={a} purpose="submission"/>
  {!response.sent && canEdit ? <AssignmentFilePicker key={`${a.id}:${a.submission_revision}`} files={response.files} change={response.changeFiles} disabled={!response.editable} replacement={response.hasSavedFiles}/> : null}
  {response.warning?<p className="field-error" role="status">{response.warning}</p>:null}
  {response.error?<LibraryError error={response.error}/>:null}
  {!response.sent&&canEdit?<button type="submit" disabled={!response.canSubmit}>Отправить на проверку</button>:!a.read_only?<p className="notice">{a.status==="done"?"Проверено преподавателем":a.status==="archived"?"Работа в архиве":"Работа отправлена преподавателю"}</p>:null}
 </form>}
 {a.feedback?<p className="notice">Комментарий преподавателя: {a.feedback}</p>:null}{a.score!==undefined?<p className="notice">Оценка: {a.score} / {a.max_score}</p>:null}</section>;
}
