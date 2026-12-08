"use client";

import { useEffect, useState } from "react";
import { learningApi, type LearningState, type LearningAttempt } from "../../shared/api/learning";
import type { ExerciseAttempt } from "../../shared/api/exercises";
import { LibraryError } from "../material-library/LibraryUI";
import { parseAttemptsPage } from "./schema";
import { parseLearningState, parseLearningAttempt, newerLearningState } from "./learning-schema";
import { Icon } from "../ui/Icon";

export function StudentLearning({ initial, lessonID }: { initial: LearningState; lessonID: string }) {
 const [state,setState]=useState(initial);
 const [error,setError]=useState<unknown>(null);
 const [busy,setBusy]=useState(false);
 const [historyPage,setHistoryPage]=useState(0);
 const [history,setHistory]=useState<{items:ExerciseAttempt[];total:number}>({items:[],total:0});
 const [results,setResults]=useState<{items:LearningAttempt[];total:number}>({items:[],total:0});
 const [resultsPage,setResultsPage]=useState(0);
 const [historyError,setHistoryError]=useState<unknown>(null);
 const [resultsError,setResultsError]=useState<unknown>(null);
 const [refresh,setRefresh]=useState(0);
 const [pastID,setPastID]=useState<string|null>(null);
 const run=state.attempt;const completed=run.status==="completed";
 function accept(value:unknown){
  const next=parseLearningState(value,state.version);
  if(next.attempt.id!==run.id||next.attempt.lesson_id!==lessonID)throw new Error("Некорректное состояние прохождения.");
  setState(current=>newerLearningState(current,next));
 }
 useEffect(()=>{
  const controller=new AbortController();
  learningApi.answers(lessonID,run.id,historyPage*20,controller.signal).then(parseAttemptsPage).then(answers=>{
   if(controller.signal.aborted)return;setHistoryError(null);setHistory(answers);
  }).catch((e:unknown)=>{if(!controller.signal.aborted)setHistoryError(e);});
  return()=>controller.abort();
 },[lessonID,run.id,historyPage,refresh]);
 useEffect(()=>{
  if(run.assignment_id)return;
  const controller=new AbortController();
  learningApi.results(lessonID,resultsPage*20,controller.signal).then(runs=>{
   if(controller.signal.aborted)return;
   if(!Array.isArray(runs.items)||!Number.isSafeInteger(runs.total)||runs.total<0)throw new Error("Некорректные результаты.");
   setResults({items:runs.items.map(parseLearningAttempt),total:runs.total});
   setResultsError(null);
  }).catch((e:unknown)=>{if(!controller.signal.aborted)setResultsError(e);});
  return()=>controller.abort();
 },[lessonID,run.assignment_id,resultsPage,refresh]);
 const shownResults=run.assignment_id?{items:[run],total:1}:results;
 async function reload(){setBusy(true);setError(null);try{accept(await learningApi.progress(lessonID,run.id));setRefresh(n=>n+1);}catch(e){setError(e);}finally{setBusy(false);}}
 return <section className="material-exercises">
  <header className="learning-progress" data-learning-id={run.id}>
   <div><h2>{completed?"Урок завершён":"Прохождение урока"}</h2><p className="muted">Прохождение {run.number} · Версия {state.version.number}</p></div>
   <dl className="learning-counts"><div><dt>Отправлено</dt><dd>{run.answered_exercises} / {run.total_exercises}</dd></div><div><dt>Верно</dt><dd>{run.correct_exercises}</dd></div><div><dt>На проверке</dt><dd>{run.pending_review}</dd></div><div><dt>Время с начала</dt><dd>{Math.floor(run.elapsed_seconds/60)} мин {run.elapsed_seconds%60} с</dd></div></dl>
   <div className="engine-actions"><button type="button" className="secondary" disabled={busy} onClick={()=>void reload()}><Icon name="arrow" size={16}/>Обновить результаты</button></div>
   {error?<LibraryError error={error}/>:null}
  </header>
  <section className="learning-history"><h2>История ответов</h2>{historyError?<LibraryError error={historyError} retry={()=>setRefresh(n=>n+1)}/>:null}
   {!history.items.length?<p className="muted">Ответов пока нет.</p>:history.items.map(a=><article key={a.id} className="learning-history-item"><h3>{a.prompt}</h3><p className="muted">Попытка {a.attempt_number} · Версия {a.version} · Подсказок: {a.hints_used} · {a.elapsed_seconds} с</p><p className="engine-written-solution">{a.answer.value??a.answer.selected?.join(", ")}</p><strong>{a.status==="correct"?"Верно":a.status==="incorrect"?"Неверно":"Требует проверки преподавателем"}</strong>{a.feedback?<p>{a.feedback}</p>:null}</article>)}
   <PageButtons page={historyPage} total={history.total} setPage={setHistoryPage}/>
  </section>
  <section className="learning-history"><h2>Мои прохождения</h2>{resultsError?<LibraryError error={resultsError} retry={()=>setRefresh(n=>n+1)}/>:null}{shownResults.items.map(r=><article key={r.id} className="learning-history-item"><h3>Прохождение {r.number}</h3><p>{r.status==="completed"?"Завершено":"В процессе"} · Верно: {r.correct_exercises} / {r.total_exercises} · На проверке: {r.pending_review} · Ошибочных попыток: {r.incorrect_attempts}</p>{r.id!==run.id?<button type="button" className="secondary" onClick={()=>setPastID(r.id)}>История прохождения {r.number}<Icon name="book" size={16}/></button>:null}</article>)}<PageButtons page={resultsPage} total={shownResults.total} setPage={setResultsPage}/>{pastID?<PastAnswers key={pastID} lessonID={lessonID} runID={pastID}/>:null}</section>
 </section>;
}
function PageButtons({page,total,setPage}:{page:number;total:number;setPage:(value:number)=>void}){return total>20?<nav className="material-pagination" aria-label="Страницы результатов"><button type="button" className="secondary" disabled={!page} onClick={()=>setPage(page-1)}>Назад</button><span>{page+1} / {Math.ceil(total/20)}</span><button type="button" className="secondary" disabled={(page+1)*20>=total} onClick={()=>setPage(page+1)}>Далее</button></nav>:null;}

function PastAnswers({lessonID,runID}:{lessonID:string;runID:string}){
 const [page,setPage]=useState(0),[retry,setRetry]=useState(0);
 const key=`${runID}:${page}:${retry}`;
 const [state,setState]=useState<{key:string;items?:ExerciseAttempt[];total?:number;error?:unknown}>({key:""});
 useEffect(()=>{const controller=new AbortController();learningApi.answers(lessonID,runID,page*20,controller.signal).then(data=>{if(!controller.signal.aborted)setState({key,...parseAttemptsPage(data)});}).catch((error:unknown)=>{if(!controller.signal.aborted)setState({key,error});});return()=>controller.abort();},[lessonID,runID,page,key]);
 return <section className="learning-past" aria-label="Ответы прошлого прохождения"><h3>Ответы прошлого прохождения</h3>{state.key!==key?<p role="status">Загружаем ответы…</p>:state.error?<LibraryError error={state.error} retry={()=>setRetry(n=>n+1)}/>:<>{state.items?.map(a=><article key={a.id} className="learning-history-item"><h4>{a.prompt}</h4><p>Попытка {a.attempt_number} · Версия {a.version}</p><p className="engine-written-solution">{a.answer.value??a.answer.selected?.join(", ")}</p><strong>{a.status==="correct"?"Верно":a.status==="incorrect"?"Неверно":"Требует проверки преподавателем"}</strong>{a.feedback?<p>{a.feedback}</p>:null}</article>)}<PageButtons page={page} total={state.total??0} setPage={setPage}/></>}</section>;
}
