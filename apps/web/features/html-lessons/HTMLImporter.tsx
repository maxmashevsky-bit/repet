"use client";
import { Select } from "../ui/Select";


import Link from "next/link";
import {useRouter,useSearchParams} from "next/navigation";
import {useEffect,useRef,useState} from "react";
import {htmlApi,type HTMLInput} from "../../shared/api/html-lessons";
import {loadLibraryStructure,type CatalogCourseOption,type CatalogTopicOption} from "../../shared/api/catalog";
import {useWorkspace} from "../app-shell/AppShell";
import {ClassificationFields,CreateCourseDialog,CreateTopicDialog} from "../material-library/EditorDialogs";
import {LibraryError,LibraryLoading} from "../material-library/LibraryUI";
import {Icon} from "../ui/Icon";

const empty:HTMLInput={course_id:"",topic_id:"",title:"",summary:"",track:"school",grade_min:1,grade_max:11,difficulty:1,filename:"",source:"",rights_status:"own",license:"",source_label:""};
export function HTMLImporter(){
 const {dashboard}=useWorkspace(),router=useRouter(),search=useSearchParams(),id=search.get("lesson")??"";
 const [input,setInput]=useState(empty),[structure,setStructure]=useState<{courses:CatalogCourseOption[];topics:CatalogTopicOption[]}|null>(null),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(null),[dialog,setDialog]=useState<"course"|"topic"|null>(null),[confirmed,setConfirmed]=useState(false);
 const pending=useRef<{fingerprint:string;id:string}|null>(null),gate=useRef(false);
 useEffect(()=>{
  if(dashboard.user.role!=="tutor")return;
  const controller=new AbortController();
  async function load(){
   const data=await loadLibraryStructure(controller.signal,dashboard.user.id);
   let initial=empty;
   if(id){
    const lesson=await htmlApi.get(id,"","",controller.signal);
    const source=await htmlApi.source(id,lesson.version.id);
    initial={...empty,...lesson.version,course_id:lesson.course_id,source:source.source};
   }else if(data.courses[0]){
    const courseID=data.courses[0].id;
    initial={...empty,course_id:courseID,topic_id:data.topics.find(topic=>topic.course_id===courseID)?.id??""};
   }
   if(!controller.signal.aborted){setStructure(data);setInput(initial);}
  }
  load().catch(error=>{if(!controller.signal.aborted)setError(error);});
  return()=>controller.abort();
 },[id,dashboard.user.id,dashboard.user.role]);
 if(dashboard.user.role!=="tutor")return <p className="notice">Импорт доступен только преподавателю.</p>;
 if(!structure&&error)return <LibraryError error={error} retry={()=>location.reload()}/>;
 const course=structure?.courses.find(c=>c.id===input.course_id);
 async function fileChanged(file:File|undefined){if(!file)return;setError(null);try{if(file.size>512*1024||!/.+\.html?$/i.test(file.name))throw new Error("Нужен HTML-файл в UTF-8 размером до 512 КБ.");const source=new TextDecoder("utf-8",{fatal:true,ignoreBOM:true}).decode(await file.arrayBuffer());setInput(v=>({...v,source,filename:file.name}));}catch{setError(new Error("Не удалось прочитать HTML. Допускается UTF-8, до 512 КБ."));}}
 async function save(e:React.FormEvent){e.preventDefault();if(gate.current)return;gate.current=true;setBusy(true);setError(null);try{const payload:HTMLInput={course_id:input.course_id,topic_id:input.topic_id,title:input.title,summary:input.summary,track:input.track,grade_min:input.grade_min,grade_max:input.grade_max,difficulty:input.difficulty,filename:input.filename,source:input.source,rights_status:input.rights_status,license:input.license,source_label:input.source_label};const fingerprint=JSON.stringify(payload);if(pending.current?.fingerprint!==fingerprint)pending.current={fingerprint,id:crypto.randomUUID()};const lesson=await htmlApi.import(payload,pending.current.id,id);router.push(`/tasks/library/html/${lesson.id}`);}catch(e){setError(e);}finally{gate.current=false;setBusy(false);}}
 return <section className="html-importer material-editor"><Link className="inline-link material-back" href="/tasks/library/html">К HTML-урокам</Link><header className="material-page-heading"><div><p className="material-kicker">Собственный материал</p><h1>{id?"Новая версия HTML":"Импорт HTML-урока"}</h1></div></header>{error?<LibraryError error={error}/>:null}{!structure?<LibraryLoading/>:<form className="form-stack" onSubmit={save}><fieldset className="material-fieldset" disabled={busy}><label className="html-upload"><Icon name="attach" size={28}/><span>{input.filename||"HTML-файл · UTF-8 · до 512 КБ"}</span><input type="file" aria-label="HTML-файл" accept=".html,.htm,text/html" onChange={e=>void fileChanged(e.target.files?.[0])}/></label><label>Название<input maxLength={180} value={input.title} onChange={e=>setInput({...input,title:e.target.value})} placeholder="Название из HTML, если поле пустое"/></label><label>Краткое описание<textarea maxLength={10000} rows={3} value={input.summary} onChange={e=>setInput({...input,summary:e.target.value})}/></label><div className="html-classification-row"><label>Курс<Select aria-label="Курс" required disabled={Boolean(id)} value={input.course_id} onChange={e=>setInput({...input,course_id:e.target.value,topic_id:""})}><option value="">Выберите курс</option>{structure.courses.map(c=><option key={c.id} value={c.id}>{c.title}</option>)}</Select></label><button type="button" className="secondary" disabled={Boolean(id)} onClick={()=>setDialog("course")}><Icon name="plus" size={16}/>Новый курс</button><label>Тема<Select aria-label="Тема" required value={input.topic_id} onChange={e=>setInput({...input,topic_id:e.target.value})}><option value="">Выберите тему</option>{structure.topics.filter(t=>t.course_id===input.course_id).map(t=><option key={t.id} value={t.id}>{t.title}</option>)}</Select></label><button type="button" className="secondary" disabled={!course} onClick={()=>setDialog("topic")}><Icon name="plus" size={16}/>Новая тема</button></div><ClassificationFields value={input} change={patch=>setInput({...input,...patch})}/><label>Права использования<Select aria-label="Права использования" value={input.rights_status} onChange={e=>setInput({...input,rights_status:e.target.value as HTMLInput["rights_status"]})}><option value="own">Мой материал</option><option value="permission">Есть разрешение автора</option><option value="open_license">Открытая лицензия</option></Select></label><label>Лицензия / разрешение<textarea maxLength={2000} required={input.rights_status!=="own"} value={input.license} onChange={e=>setInput({...input,license:e.target.value})} rows={2}/></label><label>Источник<input maxLength={1000} value={input.source_label} onChange={e=>setInput({...input,source_label:e.target.value})}/></label><label className="check-row"><input type="checkbox" checked={confirmed} onChange={e=>setConfirmed(e.target.checked)} required/>Подтверждаю право загрузить этот материал</label></fieldset><button type="submit" disabled={busy||!input.source||!confirmed||!input.topic_id||input.grade_min>input.grade_max}><Icon name="check" size={18}/>{busy?"Сохраняем…":"Сохранить и просмотреть"}</button></form>}
 {dialog==="course"?<CreateCourseDialog close={()=>setDialog(null)} created={c=>{setStructure(v=>v?{...v,courses:[...v.courses,c]}:v);setInput(v=>({...v,course_id:c.id,topic_id:""}));setDialog(null);}}/>:dialog==="topic"&&course?<CreateTopicDialog course={course} topics={structure?.topics.filter(t=>t.course_id===course.id)??[]} close={()=>setDialog(null)} created={t=>{setStructure(v=>v?{...v,topics:[...v.topics,t]}:v);setInput(v=>({...v,topic_id:t.id}));setDialog(null);}}/>:null}
 </section>;
}
