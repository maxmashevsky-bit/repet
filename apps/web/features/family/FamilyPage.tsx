"use client";

import Link from "next/link";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { familyApi, type GuardianLink, type GuardianNote } from "../../shared/api/family";
import type { CatalogPage } from "../../shared/api/catalog";
import { useWorkspace } from "../app-shell/AppShell";
import { StudentPicker } from "../learning-analytics/AnalyticsPage";
import { Icon } from "../ui/Icon";
import { ReviewPager } from "../learning-reviews/ReviewUI";
import { parseGuardianInvite, parseGuardianLinks, parseGuardianNote, parseGuardianNotes } from "./model";
import { FamilyError, familyDate } from "./FamilyUI";
import { FamilyBilling, PendingPayments, RefundRequests } from "./FamilyPayments";

export function FamilyPage() {
  const { dashboard } = useWorkspace();
  const [studentID, setStudentID] = useState("");
  const [revision, setRevision] = useState(0);
  const tutor = dashboard.user.role === "tutor";
  const refresh = () => setRevision(value => value + 1);

  useEffect(() => {
    if (!tutor) return;
    const { hash, search } = window.location;
    const view = new URLSearchParams(search).get("view");
    const id = hash === "#refund-requests" || view === "refunds" ? "refund-requests" :
      hash === "#payment-queue" || view === "payments" ? "payment-queue" : undefined;
    if (!id) return;
    const queue = document.getElementById(id);
    queue?.focus({preventScroll: true});
    queue?.scrollIntoView({block: "start"});
  }, [tutor]);

  return <section className="family-page">
    <Link href="/settings" className="inline-link material-back"><Icon name="arrow" className="back" size={17}/>Личный кабинет</Link>
    <header className="material-page-heading"><h1>Семья</h1></header>
    {tutor && <section className="family-section">
      <header><h2>Ученик и родитель</h2><Link className="inline-link" href="/dashboard#invite-student">Добавить ученика<Icon name="plus" size={16}/></Link></header>
      <StudentPicker value={studentID} change={setStudentID}/>
      {studentID && <GuardianForm key={studentID} studentID={studentID} onCreated={refresh}/>}
    </section>}
    {tutor && <PendingPayments revision={revision} refresh={refresh}/>}
    {tutor && <RefundRequests revision={revision} refresh={refresh}/>}
    {tutor && studentID && <FamilyBilling key={studentID} studentID={studentID} revision={revision}/>}
    {!tutor && dashboard.user.role==="student" && dashboard.relations.length>0 && <FamilyBilling key={dashboard.user.id} studentID={dashboard.user.id} self revision={revision}/>}
    <FamilyLinks revision={revision} refresh={refresh}/>
    {dashboard.user.role === "student" && <section className="family-section">
      <h2>Доступ к моим результатам</h2><GuardianForm onCreated={refresh}/>
    </section>}
    {tutor && studentID && <section className="family-section">
      <h2>Комментарии для родителей</h2><NoteEditor key={studentID} studentID={studentID}/>
    </section>}
  </section>;
}

function FamilyLinks({revision, refresh}: {revision: number; refresh: () => void}) {
  const { dashboard } = useWorkspace();
  const userID = dashboard.user.id;
  const [offset, setOffset] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const key = `${offset}:${revision}`;
  const [data, setData] = useState<{key: string; page?: CatalogPage<GuardianLink>; error?: unknown}>({key: ""});

  useEffect(() => {
    const c = new AbortController();
    familyApi.links(offset, c.signal).then(parseGuardianLinks)
      .then(page => { if (!c.signal.aborted) setData({key, page}); })
      .catch((error: unknown) => { if (!c.signal.aborted) setData({key, error}); });
    return () => c.abort();
  }, [key, offset]);

  async function update(linkID: string, action: "confirm" | "revoke") {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      if (action === "confirm") await familyApi.confirmGuardian(linkID);
      else await familyApi.revoke(linkID);
      refresh();
    } catch (e) { setError(e); } finally { setBusy(false); }
  }

  return <section className="family-section">
    <header><h2>Подтверждённые связи и приглашения</h2><button type="button" className="secondary" onClick={refresh}>Обновить связи</button></header>
    {error ? <FamilyError error={error}/> : null}
    {data.key !== key ? <p role="status">Загружаем связи…</p> : data.error ? <FamilyError error={data.error} retry={refresh}/> : data.page && <>
      {!data.page.items.length && <p className="muted">Родительских связей пока нет.</p>}
      <div className="family-links">{data.page.items.map(link => {
        const child = link.student_id === userID;
        const parent = link.guardian_id === userID;
        const teacher = !child && !parent && dashboard.user.role === "tutor";
        const pending = link.status === "pending" || link.status === "awaiting_student";
        const expired = pending && new Date(link.expires_at) <= new Date();
        const relation = teacher && dashboard.relations.find(r => r.student_id === link.student_id && r.status === "active");
        const status = expired ? "Срок приглашения истёк" : {
          awaiting_student: "Ожидает согласия ученика", pending: "Ожидает подтверждения родителя",
          active: "Доступ открыт", revoked: "Доступ отозван"
        }[link.status];
        return <article key={link.id}>
          <div><h3>{child ? link.guardian_email : link.student_name}</h3>
            {teacher && <p>{link.guardian_email}</p>}
            <p>{status}</p>
            {pending && !expired && <small>До {familyDate(link.expires_at)}</small>}
            {child && !expired && link.status === "awaiting_student" && <p>После вашего согласия этот родитель сможет принять приглашение и видеть ваше расписание, задания и учебные результаты.</p>}
          </div>
          <div className="actions">
            {child && !expired && link.status === "awaiting_student" && <button type="button" disabled={busy} onClick={() => void update(link.id, "confirm")}>Разрешить доступ родителю</button>}
            {parent && link.status === "active" && <Link className="button" href={`/family/${link.student_id}`}>Кабинет ребёнка<Icon name="arrow" size={17}/></Link>}
            {teacher && <Link className="inline-link" href={relation ? `/calendar/planner?relation=${relation.id}` : "/calendar/planner"}>Рабочий план</Link>}
            {link.status !== "revoked" && (!teacher || pending) && <button type="button" className="secondary" disabled={busy} onClick={() => void update(link.id, "revoke")}>{pending ? "Отменить приглашение" : "Отозвать доступ"}</button>}
          </div>
        </article>;
      })}</div>
      <ReviewPager page={data.page} label="Страницы семейных связей" change={setOffset}/>
    </>}
  </section>;
}

function GuardianForm({studentID, onCreated}: {studentID?: string; onCreated: () => void}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [invite, setInvite] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const form = e.currentTarget;
    const email = String(new FormData(form).get("email") ?? "");
    setBusy(true);
    setError(undefined);
    setInvite("");
    try {
      const result = studentID ? await familyApi.requestGuardian(studentID, email) : await familyApi.invite(email);
      setInvite(new URL(parseGuardianInvite(result).accept_url, location.origin).href);
      form.reset();
      onCreated();
    } catch (e) { setError(e); } finally { setBusy(false); }
  }

  return <>
    <form className="family-invite-form" onSubmit={submit}>
      <label>Email родителя<input type="email" name="email" autoComplete="off" maxLength={254} required/></label>
      {studentID ? <p className="muted">Ученик подтвердит запрос в разделе «Семья». Родителю передайте личную ссылку.</p> :
        <label className="family-consent"><input type="checkbox" required/><span>Разрешаю просмотр моего расписания, заданий и учебных результатов.</span></label>}
      <button type="submit" disabled={busy}>{busy ? "Создаём…" : studentID ? "Пригласить родителя" : "Создать приглашение"}<Icon name="plus" size={17}/></button>
    </form>
    {error ? <FamilyError error={error}/> : null}
    {invite && <div className="family-invite-created" role="status">
      <label>Личная ссылка для родителя<input readOnly value={invite} onFocus={e => e.currentTarget.select()}/></label>
      <button className="secondary" type="button" onClick={() => void navigator.clipboard.writeText(invite).catch(setError)}>Скопировать ссылку</button>
      {!studentID && <Link href={invite}>Открыть приглашение<Icon name="arrow" size={17}/></Link>}
    </div>}
  </>;
}

function NoteEditor({studentID}:{studentID:string}){
 const[revision,setRevision]=useState(0),[offset,setOffset]=useState(0),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>(),[data,setData]=useState<{key:string;page?:CatalogPage<GuardianNote>;error?:unknown}>({key:""});const key=`${revision}:${offset}`,pending=useRef<{body:string;id:string}|undefined>(undefined);
 useEffect(()=>{const c=new AbortController();familyApi.notes(studentID,offset,c.signal).then(parseGuardianNotes).then(page=>{if(!c.signal.aborted)setData({key,page});}).catch((error:unknown)=>{if(!c.signal.aborted)setData({key,error});});return()=>c.abort();},[studentID,offset,key]);
 async function submit(e:FormEvent<HTMLFormElement>){e.preventDefault();if(busy)return;const form=e.currentTarget,body=String(new FormData(form).get("body")??"").trim();if(pending.current?.body!==body)pending.current={body,id:crypto.randomUUID()};setBusy(true);setError(undefined);try{parseGuardianNote(await familyApi.note({student_id:studentID,body,request_id:pending.current.id}));pending.current=undefined;form.reset();setOffset(0);setRevision(n=>n+1);}catch(e){setError(e);}finally{setBusy(false);}}
 async function withdraw(id:string){if(busy)return;setBusy(true);setError(undefined);try{await familyApi.withdraw(id);setRevision(n=>n+1);}catch(e){setError(e);}finally{setBusy(false);}}
 return <><form className="family-invite-form" onSubmit={submit}><label>Комментарий для родителя<textarea name="body" rows={4} maxLength={4000} required/></label><label className="family-consent"><input type="checkbox" required/><span>Этот комментарий можно показывать подтверждённым родителям ученика.</span></label><button disabled={busy} type="submit">Опубликовать комментарий<Icon name="send" size={17}/></button></form>{error?<FamilyError error={error}/>:null}{data.key!==key?<p role="status">Загружаем комментарии…</p>:data.error?<FamilyError error={data.error} retry={()=>setRevision(n=>n+1)}/>:data.page?<><div className="family-notes">{data.page.items.map(n=><article key={n.id}><p>{n.body}</p><small>{familyDate(n.created_at)}</small><button type="button" className="secondary" disabled={busy} onClick={()=>void withdraw(n.id)}>Снять с публикации</button></article>)}</div><ReviewPager page={data.page} label="Страницы комментариев" change={setOffset}/></>:null}</>;
}
