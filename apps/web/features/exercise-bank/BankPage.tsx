"use client";
import { Select } from "../ui/Select";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { bankApi, type BankExercise, type BankQuery } from "../../shared/api/exercise-bank";
import { catalogApi, allCatalogPages, type AnswerKey, type CatalogPage, type Course, type Topic } from "../../shared/api/catalog";
import { useWorkspace } from "../app-shell/AppShell";
import { TaskSectionNav } from "../tasks/TaskSectionNav";
import { Icon } from "../ui/Icon";
import { ExerciseRenderer } from "../exercise-engine/ExerciseRenderer";
import { LibraryError, LibraryLoading, countLabel, difficultyLabels } from "../material-library/LibraryUI";
import { directionLabels, moveSelection } from "./model";

export function BankPage(){
 const {dashboard}=useWorkspace();return dashboard.user.role==="tutor"?<TeacherBank/>:<section><TaskSectionNav/><h1>Банк упражнений</h1><p>Этот раздел доступен преподавателю.</p><Link href="/tasks/library">В библиотеку</Link></section>;
}
function TeacherBank(){
 const {dashboard}=useWorkspace(),router=useRouter();
 const [filter,setFilter]=useState<BankQuery>({}),[offset,setOffset]=useState(0),[retry,setRetry]=useState(0),[selected,setSelected]=useState<BankExercise[]>([]);
 const [filtersOpen,setFiltersOpen]=useState(false);
 const searchForm=useRef<HTMLFormElement>(null);
 const [data,setData]=useState<{key:string;page?:CatalogPage<BankExercise>;topics?:string[];subtopics?:string[];error?:unknown}>({key:""});
 const [structure,setStructure]=useState<{courses:Course[];topics:Topic[];error?:unknown}>(),[course,setCourse]=useState("");
 const [busy,setBusy]=useState(false),[error,setError]=useState<unknown>();const guard=useRef(false),nonce=useRef<{body:string;id:string}|undefined>(undefined);
 const key=JSON.stringify([filter,offset,retry]);
 useEffect(()=>{const c=new AbortController();Promise.all([bankApi.list({...filter,limit:20,offset},c.signal),bankApi.facets({...filter,subtopic:undefined},c.signal)]).then(([page,facets])=>{if(!c.signal.aborted)setData({key,page,...facets});}).catch((error:unknown)=>{if(!c.signal.aborted)setData({key,error});});return()=>c.abort();},[filter,offset,retry,key]);
 useEffect(()=>{const c=new AbortController();allCatalogPages<Course>(offset=>catalogApi.courses({author_id:dashboard.user.id,status:"published",limit:100,offset},c.signal)).then(async courses=>({courses,topics:(await Promise.all(courses.map(course=>allCatalogPages<Topic>(offset=>catalogApi.topics(course.id,{status:"published",limit:100,offset},c.signal))))).flat()})).then(value=>{if(!c.signal.aborted)setStructure(value);}).catch((error:unknown)=>{if(!c.signal.aborted)setStructure({courses:[],topics:[],error});});return()=>c.abort();},[dashboard.user.id,retry]);
 function change(field:string,value:string){setOffset(0);setFilter(f=>({...f,[field]:value,...(field==="direction"?{exam_number:""}:{}),...(field==="topic"?{subtopic:""}:{})}));}
 function resetFilters(){
  searchForm.current?.reset();
  setFilter({});
  setOffset(0);
 }
 async function save(e:FormEvent<HTMLFormElement>){e.preventDefault();if(guard.current)return;const f=new FormData(e.currentTarget);const body={title:String(f.get("title")).trim(),course_id:course,topic_id:String(f.get("topic_id")),bank_ids:selected.map(e=>e.id)};const text=JSON.stringify(body);if(nonce.current?.body!==text)nonce.current={body:text,id:crypto.randomUUID()};guard.current=true;setBusy(true);setError(undefined);try{const item=await bankApi.createCollection({...body,request_id:nonce.current.id});router.push(`/tasks/library/bank/collections/${item.id}`);}catch(e){setError(e);}finally{guard.current=false;setBusy(false);}}
 const loading=data.key!==key,total=data.page?.total??0;
 return <section className="material-library bank-page"><TaskSectionNav/><header className="material-page-heading"><div><p className="material-kicker">Математика · 5–11 классы</p><h1>Банк упражнений</h1></div><Link className="button secondary" href="/tasks/library/bank/collections"><Icon name="book" size={18}/>Мои подборки</Link></header>
 <nav className="task-section-nav" aria-label="Формат материалов"><Link href="/tasks/library">Библиотека</Link><Link href="/tasks/library/bank" className="active">Банк упражнений</Link></nav>
 <form ref={searchForm} role="search" className="material-search" onSubmit={e=>{e.preventDefault();change("q",String(new FormData(e.currentTarget).get("q")).trim());}}><Icon name="search" size={20}/><input name="q" aria-label="Поиск упражнений" placeholder="Условие, тема или источник" maxLength={200}/><button type="submit">Найти<Icon name="arrow" size={17}/></button></form>
 <button className="secondary material-filter-toggle" type="button" aria-expanded={filtersOpen} aria-controls="bank-filters" onClick={()=>setFiltersOpen(open=>!open)}>Фильтры<Icon name="chevron" size={17}/></button>
 <div className="bank-workspace"><aside id="bank-filters" className={`material-filters material-collapsible-filters${filtersOpen?" is-open":""}`} aria-label="Фильтры банка"><div className="material-filter-heading"><h2>Фильтры</h2><button className="inline-link" type="button" onClick={resetFilters}>Сбросить</button></div>
 <label>Направление<Select value={filter.direction??""} onChange={e=>change("direction",e.target.value)}><option value="">Все направления</option>{Object.entries(directionLabels).map(([v,label])=><option key={v} value={v}>{label}</option>)}</Select></label>
 <label>Предмет<Select value="math" disabled><option value="math">Математика</option></Select></label>
 <label>Класс<Select value={filter.grade??""} onChange={e=>change("grade",e.target.value)}><option value="">5–11 классы</option>{Array.from({length:7},(_,i)=><option key={i} value={i+5}>{i+5} класс</option>)}</Select></label>
 <label>Номер экзаменационного задания<input aria-label="Номер экзаменационного задания" type="number" min={1} max={100} value={filter.exam_number??""} onChange={e=>change("exam_number",e.target.value)}/></label>
 <label>Тема<Select value={filter.topic??""} onChange={e=>change("topic",e.target.value)}><option value="">Все темы</option>{data.topics?.map(t=><option key={t}>{t}</option>)}</Select></label>
 <label>Подтема<Select value={filter.subtopic??""} onChange={e=>change("subtopic",e.target.value)}><option value="">Все подтемы</option>{data.subtopics?.map(t=><option key={t}>{t}</option>)}</Select></label>
 <label>Сложность<Select value={filter.difficulty??""} onChange={e=>change("difficulty",e.target.value)}><option value="">Любая</option>{difficultyLabels.slice(1).map((t,i)=><option key={t} value={i+1}>{t}</option>)}</Select></label>
 </aside><div className="bank-results" aria-live="polite"><div className="material-results-heading"><h2>Упражнения</h2>{!loading&&data.page?<span>{countLabel(total)}</span>:null}</div>
 {loading?<LibraryLoading/>:data.error?<LibraryError error={data.error} retry={()=>setRetry(n=>n+1)}/>:!data.page?.items.length?<div className="material-empty"><Icon name="search" size={28}/><h2>Упражнений не найдено</h2><Link href="/tasks/library">Открыть свои уроки</Link></div>:data.page.items.map(item=><article className="bank-exercise-row" key={item.id}><label className="bank-select"><input type="checkbox" checked={selected.some(s=>s.id===item.id)} disabled={busy||selected.length>=100&&!selected.some(s=>s.id===item.id)} onChange={e=>setSelected(items=>e.target.checked?[...items,item]:items.filter(s=>s.id!==item.id))}/><span>{item.topic}{item.subtopic?` / ${item.subtopic}`:""}</span></label><p className="bank-condition">{item.exercise.prompt}</p><p className="muted">{directionLabels[item.direction]} · {item.grade} класс{item.exam_number?` · № ${item.exam_number}`:""} · {difficultyLabels[item.exercise.difficulty]}</p><BankPreview item={item}/></article>)}
 {!loading&&total>20?<nav className="material-pagination" aria-label="Страницы банка"><button className="secondary" disabled={offset===0} onClick={()=>setOffset(o=>Math.max(0,o-20))}><Icon name="arrow" className="back" size={16}/>Назад</button><span>{offset/20+1} / {Math.ceil(total/20)}</span><button className="secondary" disabled={offset+20>=total} onClick={()=>setOffset(o=>o+20)}>Далее<Icon name="arrow" size={16}/></button></nav>:null}
 </div><aside className="bank-selection"><h2>Подборка <span>{selected.length}</span></h2>{selected.length?<ol>{selected.map((item,i)=><li key={item.id}><span>{item.exercise.prompt}</span><div className="bank-order"><button type="button" className="icon-button" title="Поднять" aria-label={`Поднять упражнение ${i+1}`} disabled={i===0||busy} onClick={()=>setSelected(items=>moveSelection(items,i,-1))}><Icon name="chevron" className="bank-up" size={16}/></button><button type="button" className="icon-button" title="Опустить" aria-label={`Опустить упражнение ${i+1}`} disabled={i===selected.length-1||busy} onClick={()=>setSelected(items=>moveSelection(items,i,1))}><Icon name="chevron" className="bank-down" size={16}/></button><button type="button" className="icon-button" title="Убрать" aria-label={`Убрать упражнение ${i+1}`} disabled={busy} onClick={()=>setSelected(items=>items.filter(s=>s.id!==item.id))}><Icon name="close" size={16}/></button></div></li>)}</ol>:<p className="muted">Пока нет выбранных упражнений.</p>}
 <form onSubmit={save}><fieldset disabled={busy}><legend>Сохранение подборки</legend><label>Название подборки<input name="title" maxLength={200} required/></label><label>Курс подборки<Select value={course} onChange={e=>setCourse(e.target.value)} required><option value="">Выберите курс</option>{structure?.courses.map(c=><option value={c.id} key={c.id}>{c.title}</option>)}</Select></label><label>Тема подборки<Select key={course} name="topic_id" required><option value="">Выберите тему</option>{structure?.topics.filter(t=>t.course_id===course).map(t=><option value={t.id} key={t.id}>{t.title}</option>)}</Select></label></fieldset>{structure?.error?<LibraryError error={structure.error}/>:null}{error?<LibraryError error={error}/>:null}<button type="submit" disabled={busy||!selected.length||!course}><Icon name="check" size={18}/>{busy?"Сохраняем…":"Сохранить подборку"}</button></form></aside></div></section>;
}
function BankPreview({item}:{item:BankExercise}){
 const [key,setKey]=useState<AnswerKey>(),[error,setError]=useState<unknown>(),[busy,setBusy]=useState(false);
 return <details className="bank-preview"><summary>Предпросмотр и источник</summary><ExerciseRenderer exercise={item.exercise}/><dl><dt>Источник</dt><dd>{item.source}</dd><dt>Авторство</dt><dd>{item.attribution}</dd><dt>Условия использования</dt><dd>{item.license}</dd><dt>Добавил</dt><dd>{item.author_name}</dd></dl>{key?<div className="bank-solution"><strong>Ответ</strong><p>{key.answer==="[manual]"?"Ручная проверка":key.answer}</p><strong>Решение</strong><p>{key.explanation||"Не указано"}</p></div>:<button type="button" className="secondary" disabled={busy} onClick={async()=>{setBusy(true);setError(undefined);try{setKey(await bankApi.key(item.id));}catch(e){setError(e);}finally{setBusy(false);}}}>Показать решение</button>}{error?<LibraryError error={error}/>:null}</details>;
}
