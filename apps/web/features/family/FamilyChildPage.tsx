"use client";
import Link from "next/link";
import { useEffect,useState,type FormEvent } from "react";
import { familyApi,type FamilyQuery,type FamilySectionReport,type FamilyEvent,type FamilyLesson } from "../../shared/api/family";
import { formatDateTime, formatTime, todayISO } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { DailyChart } from "../learning-analytics/AnalyticsPage";
import { metricSample,percentage } from "../learning-analytics/model";
import { ReviewPager } from "../learning-reviews/ReviewUI";
import { Icon } from "../ui/Icon";
import { BrandMark } from "../ui/Brand";
import { familyRange,parseFamilySection } from "./model";
import { FamilyError,familyDate } from "./FamilyUI";
import { FamilyBilling } from "./FamilyPayments";
import styles from "./FamilyBilling.module.css";
const views=[["overview","Успеваемость"],["lessons","Расписание"],["billing","Оплата"],["assignments","Задания"],["results","Результаты"],["exams","Пробники"],["notes","Комментарии"],["events","События"]]as const;
type View=typeof views[number][0];
const eventTitles:Record<FamilyEvent["kind"],string>={lesson:"Изменения в расписании",assignment:"Новое или обновлённое задание",submitted:"Работа сдана",graded:"Домашняя работа проверена",completed:"Прохождение завершено",reviewed:"Решение проверено",note:"Комментарий преподавателя"};
const statuses:Record<string,string>={scheduled:"Запланировано",cancelled:"Отменено",completed:"Завершено",assigned:"Назначено",submitted:"На проверке",revision:"На доработке",done:"Выполнено",overdue:"Срок истёк",correct:"Верно",incorrect:"Нужно повторить",needs_review:"Ожидает проверки"};
export function FamilyChildPage({studentID, initialView = "overview", focusID}: {
  studentID: string;
  initialView?: View;
  focusID?: string;
}) {
 const { dashboard: { user: { id: accountID, timezone } } } = useWorkspace();
 const[query,setQuery]=useState<FamilyQuery>(()=>familyRange()),[view,setView]=useState<View>(initialView),[revision,setRevision]=useState(0),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(),[data,setData]=useState<{key:string;report?:FamilySectionReport;error?:unknown}>({key:""});const section=view==="billing"?"header":view;
 const focus = view === initialView ? focusID : undefined;
 const key=JSON.stringify([accountID,studentID,query,section,revision,focus]);
 useEffect(()=>{const c=new AbortController();familyApi.report(studentID,query,c.signal,section,focus).then(value=>parseFamilySection(value,section)).then(report=>{if(report.student.id!==studentID)throw new Error("Некорректный кабинет ребёнка.");if(!c.signal.aborted)setData({key,report});}).catch((error:unknown)=>{if(!c.signal.aborted)setData({key,error});});return()=>c.abort();},[studentID,query,section,key,focus]);
 useEffect(() => {
  const revalidate = () => setRevision((value) => value + 1);
  const onPageShow = (event: PageTransitionEvent) => { if (event.persisted) revalidate(); };
  window.addEventListener("focus", revalidate);
  window.addEventListener("pageshow", onPageShow);
  return () => {
    window.removeEventListener("focus", revalidate);
    window.removeEventListener("pageshow", onPageShow);
  };
 }, []);
 function period(e:FormEvent<HTMLFormElement>){e.preventDefault();const f=new FormData(e.currentTarget);setQuery({...familyRange(),from:String(f.get("from")),to:String(f.get("to"))});}
 async function read(){if(busy)return;setBusy(true);setError(undefined);try{await familyApi.read(studentID);setRevision(n=>n+1);}catch(e){setError(e);}finally{setBusy(false);}}
 function pager(page:{offset:number;limit:number;total:number},field:keyof Omit<FamilyQuery,"from"|"to">,label:string){return <ReviewPager page={page} label={label} change={n=>setQuery(q=>({...q,[field]:n}))}/>;}
 const r=data.key===key?data.report:undefined;
 const header=r?.student.id===studentID?r:undefined;
 return <section className={`family-child ${view==="billing" ? styles.billingPage : ""}`}>
  <Link href="/family" className="inline-link material-back"><Icon name="arrow" className="back" size={17}/>Семья</Link>
  <header className="material-page-heading"><div>{view==="billing" ? <>
    <h1>Оплата и баланс</h1>{header && <p>{header.student.display_name}</p>}
  </> : <><p className="material-kicker">Родительский доступ</p><h1>{header?.student.display_name??"Кабинет ребёнка"}</h1></>}</div>{view!=="billing"?<button className="secondary" type="button" onClick={()=>setRevision(n=>n+1)}>Обновить данные</button>:null}</header>
  {focus ? <Link className="inline-link" href={`/family/${encodeURIComponent(studentID)}?view=${view}`}>
    {view === "assignments" ? "Все задания" : "К расписанию"}
  </Link> : view!=="billing"?<form className="family-period" onSubmit={period}><label>Начало периода<input type="date" name="from" key={`from:${query.from}`} defaultValue={query.from} required/></label><label>Конец периода<input type="date" name="to" key={`to:${query.to}`} defaultValue={query.to} required/></label><button type="submit" className="secondary"><Icon name="calendar" size={17}/>Показать</button></form>:null}
  <div className="family-tabs" role="group" aria-label="Учебные данные ребёнка">{views.map(([id,label])=><button type="button" key={id} aria-pressed={view===id} className={view===id?"active":"secondary"} onClick={()=>setView(id)}>{label}{id==="events"&&header?.unread?<span className="family-unread">{header.unread}</span>:null}</button>)}</div>{error?<FamilyError error={error}/>:null}{data.key!==key?<p role="status">Загружаем учебные данные…</p>:data.error?<FamilyError error={data.error} retry={()=>setRevision(n=>n+1)}/>:r?<>
  {view==="overview"&&r.summary&&r.topics&&r.timeline?<><FamilyOverview studentID={studentID} timezone={timezone}/><dl className="analytics-summary family-summary"><div><dt>Верно среди оценённых</dt><dd>{percentage(r.summary.accuracy)}</dd><dd className="metric-detail">{metricSample(r.summary)}</dd></div><div><dt>Отправлено ответов</dt><dd>{r.summary.attempts}</dd><dd className="metric-detail">Ошибочных попыток: {r.summary.mistakes}</dd></div><div><dt>Ожидают проверки</dt><dd>{r.summary.pending}</dd></div><div><dt>С подсказками</dt><dd>{r.summary.hinted}</dd><dd className="metric-detail">Раскрыто подсказок: {r.summary.hints}</dd></div></dl><section className="family-section"><h2>Динамика решений</h2><DailyChart report={{timeline:r.timeline}}/></section><section className="family-section"><h2>Освоение тем</h2>{!r.topics.items.length?<p className="muted">За этот период оценок пока нет.</p>:r.topics.items.map(t=><article className="family-topic" key={t.key}><div><h3>{t.topic}</h3>{t.subtopic?<p>{t.subtopic}</p>:null}<span>{{insufficient:"Мало данных",practice:"Нужно повторить",developing:"Закрепляем",secure:"Уверенный результат"}[t.level]}</span></div><div><strong>{percentage(t.accuracy)}</strong>{t.accuracy !== null && <progress value={t.accuracy} max={100} aria-label={`Освоение: ${t.topic}`}/>}<small>{metricSample(t)} · На проверке: {t.pending}</small></div></article>)}{pager(r.topics,"topic_offset","Страницы освоения тем")}</section></>:null}
  {view==="lessons"&&r.lessons?<section className="family-section"><h2>Расписание</h2>{!r.lessons.items.length?<p className="muted">{focus ? "Занятие недоступно." : "В этом периоде занятий нет."}</p>:<div className="family-rows">{r.lessons.items.map(l=><article key={l.id}><div><h3>{l.title}</h3><p>{l.tutor_name}</p></div><div><time dateTime={l.starts_at}>{formatDateTime(l.starts_at, timezone)}</time><p>До {formatTime(l.ends_at, timezone)}</p><span>{statuses[l.status]}</span></div></article>)}</div>}{focus ? null : pager(r.lessons,"lesson_offset","Страницы расписания")}</section>:null}
  {view==="billing"?<FamilyBilling studentID={studentID} guardian/>:null}
  {view==="assignments"&&r.assignments?<section className="family-section"><h2>Домашние задания и сроки</h2>{!r.assignments.items.length?<p className="muted">{focus ? "Задание недоступно." : "В этом периоде заданий нет."}</p>:<div className="family-rows">{r.assignments.items.map(a=><article key={a.id}><div><h3>{a.title}</h3><p>{[a.subject,a.topic].filter(Boolean).join(" · ")}</p><small>{a.tutor_name}</small></div><div><time dateTime={a.due_at}>До {formatDateTime(a.due_at, timezone)}</time><p>{statuses[a.status]??a.status}</p>{a.score!==null?<strong>{a.score} / {a.max_score}</strong>:null}</div></article>)}</div>}{focus ? null : pager(r.assignments,"assignment_offset","Страницы домашних заданий")}</section>:null}
  {view==="results"&&r.results?<section className="family-section"><h2>Результаты упражнений</h2>{!r.results.items.length?<p className="muted">В этом периоде ответов нет.</p>:<div className="family-results">{r.results.items.map(e=><article key={e.id}><small>{e.lesson_title} · {familyDate(e.created_at)}</small><p>{e.prompt}</p><span>{statuses[e.status]} · Отправок в периоде: {e.attempts}</span></article>)}</div>}{pager(r.results,"result_offset","Страницы результатов")}</section>:null}
  {view==="exams"&&r.exams?<section className="family-section"><h2>История пробников</h2>{!r.exams.items.length?<p className="muted">В этом периоде завершённых пробников нет.</p>:<div className="family-rows">{r.exams.items.map(e=><article key={e.id}><div><h3>{e.title}</h3><time>{familyDate(e.started_at)}</time></div><div><strong>{e.points} / {e.max_points}</strong><p>Первичные баллы</p>{e.pending?<span>Ожидают проверки: {e.pending}</span>:null}</div></article>)}</div>}{pager(r.exams,"exam_offset","Страницы пробников")}</section>:null}
  {view==="notes"&&r.notes?<section className="family-section"><h2>Комментарии преподавателей</h2>{!r.notes.items.length?<p className="muted">Опубликованных комментариев пока нет.</p>:<div className="family-notes">{r.notes.items.map(n=><article key={n.id}><h3>{n.tutor_name}</h3><p>{n.body}</p><time>{familyDate(n.created_at)}</time></article>)}</div>}{pager(r.notes,"note_offset","Страницы комментариев")}</section>:null}
  {view==="events"&&r.events?<section className="family-section"><header><h2>Учебные события</h2><button type="button" className="secondary" disabled={busy||!r.unread} onClick={()=>void read()}>Отметить прочитанными</button></header>{!r.events.items.length?<p className="muted">Новых учебных событий пока нет.</p>:<div className="family-events">{r.events.items.map(e=><article key={e.id} className={e.unread?"unread":""}><Icon name={e.kind==="lesson"?"calendar":e.kind==="note"?"chat":"task"} size={22}/><div><h3>{eventTitles[e.kind]}</h3><time>{familyDate(e.created_at)}</time></div>{e.unread?<span>Новое</span>:null}</article>)}</div>}{pager(r.events,"event_offset","Страницы учебных событий")}</section>:null}
  {view!=="billing"?<p className="muted family-updated">Обновлено {familyDate(r.generated_at)}</p>:null}
 </>:null}</section>;
}

function FamilyOverview({studentID, timezone}: {studentID: string; timezone: string}) {
  const [agenda, setAgenda] = useState<{studentID: string; lesson?: FamilyLesson; error?: true}>();
  useEffect(() => {
    const controller = new AbortController();
    const range = familyRange();
    const today = new Date().toISOString();
    familyApi.report(studentID, {...range, from:todayISO(timezone)}, controller.signal, "lessons")
      .then(value => parseFamilySection(value, "lessons"))
      .then(report => {
        if (controller.signal.aborted || report.student.id !== studentID) return;
        const lesson = report.lessons?.items.filter(item => item.status === "scheduled" && Date.parse(item.ends_at) > Date.parse(today))
          .sort((first, second) => Date.parse(first.starts_at) - Date.parse(second.starts_at))[0];
        setAgenda({studentID, lesson});
      })
      .catch(() => { if (!controller.signal.aborted) setAgenda({studentID, error:true}); });
    return () => controller.abort();
  }, [studentID, timezone]);
  const current = agenda?.studentID === studentID ? agenda : undefined;
  const lesson = current?.lesson;
  const family = `/family/${encodeURIComponent(studentID)}`;
  return <div className="dashboard-primary">
    <article className="hero-card dashboard-hero">
      <BrandMark decorative />
      <div className="hero-content">
        <p className="eyebrow">Ближайшее занятие</p>
        <h2>{lesson?.title ?? (current?.error ? "Расписание недоступно" : current ? "Нет занятий на ближайшие 30 дней" : "Загружаем расписание…")}</h2>
        {lesson && <>
          <p className="hero-meta"><Icon name="calendar" size={18}/>{formatDateTime(lesson.starts_at, timezone)}</p>
          <p className="hero-topic">{lesson.tutor_name}</p>
        </>}
        <div className="actions hero-actions">
          <Link className="button hero-primary" href={`${family}?view=lessons${lesson ? "&lesson=" + encodeURIComponent(lesson.id) : ""}`}>Открыть расписание</Link>
        </div>
      </div>
    </article>
    <aside className="panel today-card">
      <div className="section-head"><h2>Оплата занятий</h2><span className="soft-icon"><Icon name="check" size={18}/></span></div>
      <p className="muted">Баланс, чеки и пополнение.</p>
      <Link className="inline-link arrow-link" href={`${family}?view=billing`}>Открыть оплату <Icon name="arrow" size={18}/></Link>
    </aside>
  </div>;
}
