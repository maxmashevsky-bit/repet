"use client";

import Link from "next/link";
import {useEffect,useState} from "react";
import {request} from "../../shared/api/client";
import type {Assignment} from "../../shared/api/types";
import {htmlApi,type HTMLLesson} from "../../shared/api/html-lessons";
import {HTMLFrame} from "./HTMLFrame";
import {LibraryError,LibraryLoading} from "../material-library/LibraryUI";
import {useWorkspace} from "../app-shell/AppShell";
import {MaterialAssignmentPage} from "../tasks/MaterialAssignmentPage";
import {formatDateTime} from "../../shared/lib/date";
import { FileHomeworkPage } from "../tasks/file-homework/FileHomeworkPage";
import {TextAssignmentPage} from "../tasks/TextAssignmentPage";
import { AssignmentFileLinks, AssignmentFilePicker } from "../tasks/AssignmentFiles";
import { AssignmentReview } from "../tasks/AssignmentReview";
import {useAssignmentAnswer} from "../tasks/use-assignment-answer";

export function AssignmentPage({assignmentID}:{assignmentID:string}){
 const [load,setLoad]=useState<{id:string;assignment?:Assignment;lesson?:HTMLLesson;error?:unknown}>({id:""}),[retry,setRetry]=useState(0);
 useEffect(()=>{const c=new AbortController();async function run(){const assignment=await request<Assignment>(`/api/v1/assignments/${encodeURIComponent(assignmentID)}`,{signal:c.signal});const lesson=assignment.html?await htmlApi.get(assignment.html.lesson_id,assignment.html.version_id,assignmentID,c.signal):undefined;if(!c.signal.aborted)setLoad({id:assignmentID,assignment,lesson});}run().catch(error=>{if(!c.signal.aborted)setLoad({id:assignmentID,error});});return()=>c.abort();},[assignmentID,retry]);
 if(load.id!==assignmentID)return <LibraryLoading/>;
 if(load.error)return <LibraryError error={load.error} retry={()=>setRetry(n=>n+1)}/>;
 if(load.assignment?.kind==="file")return <FileHomeworkPage assignmentID={assignmentID}/>;
 return load.assignment?.html&&load.lesson?<HTMLAssigned assignment={load.assignment} lesson={load.lesson} changed={()=>setRetry(n=>n+1)}/>:load.assignment?.kind==="text"?<TextAssignmentPage key={`${load.assignment.id}:${load.assignment.status}:${load.assignment.score??""}`} assignment={load.assignment} changed={()=>setRetry(n=>n+1)}/>:<MaterialAssignmentPage assignmentID={assignmentID}/>;
}
function HTMLAssigned({assignment,lesson,changed}:{assignment:Assignment;lesson:HTMLLesson;changed:()=>void}){
 const {dashboard,refresh}=useWorkspace();
 const response=useAssignmentAnswer(assignment,dashboard.user.role==="student"?dashboard.user.id:null);
 async function submit(e:React.FormEvent){
  e.preventDefault();if(await response.submit()){changed();await refresh("notifications");}
 }
 return <section className="html-reader">
  <Link className="inline-link material-back" href="/tasks">К заданиям</Link>
  <header className="material-page-heading"><div><p className="material-kicker">Назначенный HTML-урок · Версия {lesson.version.number}</p><h1>{assignment.title}</h1><p>Сдать до {formatDateTime(assignment.due_at,dashboard.user.timezone)}</p></div></header>
  <HTMLFrame lessonID={lesson.id} versionID={lesson.version.id} assignmentID={assignment.id}/>
  {dashboard.user.role==="student"?<form className="form-stack html-assign" onSubmit={submit}>
   <h2>Ответ преподавателю</h2><label>Комментарий к выполнению<textarea value={response.answer} maxLength={8000} rows={4} disabled={!response.editable} onChange={e=>response.change(e.target.value)}/></label>
   <AssignmentFileLinks assignment={assignment} purpose="submission"/>
   {!response.sent && ["assigned", "revision"].includes(assignment.status) ? <AssignmentFilePicker key={`${assignment.id}:${assignment.submission_revision}`} files={response.files} change={response.changeFiles} disabled={!response.editable} replacement={response.hasSavedFiles}/> : null}
   {response.warning?<p className="field-error" role="status">{response.warning}</p>:null}
   {response.error?<LibraryError error={response.error}/>:null}
   {!response.sent&&["assigned","revision"].includes(assignment.status)?<button type="submit" disabled={!response.canSubmit}>Отправить на ручную проверку</button>:<p className="notice">{assignment.status==="done"?"Проверено преподавателем":"Работа отправлена преподавателю"}</p>}
   {assignment.feedback?<p>Комментарий преподавателя: {assignment.feedback}</p>:null}{assignment.score!==undefined?<p>Оценка преподавателя: {assignment.score} / {assignment.max_score}</p>:null}
  </form>:<div className="html-assign"><AssignmentReview key={assignment.id} assignment={assignment} changed={changed} heading="Ручная проверка"/></div>}
 </section>;
}
