"use client";
import { useEffect,useRef,useState,type FormEvent } from "react";
import { productApi } from "../../shared/api/client";
import type { ChatAttachment,ChatFile,Conversation,Message } from "../../shared/api/types";
import {chatApi} from "../../shared/api/chat";
import { formatTime } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";
import { usePolling } from "./usePolling";
import { mergeMessages, updateMessageReferences } from "./model.ts";
import {ChatAttachmentPicker} from "./ChatAttachmentPicker";
import {ChatAttachmentView} from "./ChatAttachmentView";

function receiptImage(attachment?: ChatAttachment | null): ChatFile | undefined {
 const file = attachment?.file;
 if (attachment?.kind === "file" && attachment.available && file && ["image/png", "image/jpeg"].includes(file.content_type)) return file;
}

export function ConversationThread({conversation,body,setBody,active,onSendAsReceipt}:{
 conversation:Conversation;
 body:string;
 setBody:(body:string)=>void;
 active:boolean;
 onSendAsReceipt?:(file:ChatFile, onSent?:()=>void)=>void;
}){
 const{dashboard,refreshChat}=useWorkspace();const[messages,setMessages]=useState<Message[]>([]),[loaded,setLoaded]=useState(false),[hasOlder,setHasOlder]=useState(false),[error,setError]=useState(""),[busy,setBusy]=useState(false),[failed,setFailed]=useState<string[]>([]);
 const[attachment,setAttachment]=useState<ChatAttachment|null>(null),[picker,setPicker]=useState(false),[removing,setRemoving]=useState(false);
 const [ending, setEnding] = useState(false);
 const feed=useRef<HTMLDivElement>(null),scrollNext=useRef(true),readSequence=useRef(0),readBusy=useRef(false),sendGate=useRef(false),olderGate=useRef(false);
 const cursor=useRef<number | undefined>(undefined);
 const reload=usePolling(async signal=>{
  const previousCursor=cursor.current;
  const thread=await refreshChat(signal,{id:conversation.id,after:previousCursor});
  if(signal.aborted)return;
  if(!thread){
   cursor.current=undefined;
   setHasOlder(false);
   setMessages([]);
   throw new Error("Диалог недоступен.");
  }
  const {messages:items,references}=thread;
  const latest=items.at(-1)?.sequence;
  if (previousCursor===undefined) setHasOlder(items.length===80);
  cursor.current=latest??previousCursor??0;
  if(items.length){
   const el=feed.current;
   scrollNext.current=!loaded||Boolean(el&&el.scrollHeight-el.scrollTop-el.clientHeight<80);
  }
  if(items.length||references?.length){
   setMessages(previous=>updateMessageReferences(items.length ? mergeMessages(previous,items,conversation.id) : previous,references));
  }
  setLoaded(true);
  setError("");
 },active,5000,e=>{setError(e instanceof Error?e.message:"Не удалось обновить чат");setLoaded(true);});

 async function markRead(){
  const last=messages.filter(m=>typeof m.sequence==="number").at(-1),el=feed.current;
  if(!active||!last?.sequence||last.sequence<=readSequence.current||readBusy.current||!document.hasFocus()||document.visibilityState!=="visible"||!el||el.scrollHeight-el.scrollTop-el.clientHeight>80)return;
  readBusy.current=true;
  try{await productApi.markMessagesRead(conversation.id,last.id);readSequence.current=last.sequence;await refreshChat();}
  catch(e){setError(e instanceof Error?e.message:"Не удалось отметить сообщения прочитанными");}finally{readBusy.current=false;}
 }
 useEffect(()=>{
  if(!active)return;
  if(scrollNext.current&&feed.current){feed.current.scrollTop=feed.current.scrollHeight;scrollNext.current=false;}
  const frame=requestAnimationFrame(()=>void markRead()),focus=()=>void markRead();window.addEventListener("focus",focus);document.addEventListener("visibilitychange",focus);return()=>{cancelAnimationFrame(frame);window.removeEventListener("focus",focus);document.removeEventListener("visibilitychange",focus);};
 });

 async function loadOlder(){if(olderGate.current)return;olderGate.current=true;const el=feed.current,before=el?.scrollHeight??0;
  try{const firstSequence=messages.find(message=>message.sequence!==undefined)?.sequence;
   const page=firstSequence===undefined ? {offset:messages.filter(message=>!message.id.startsWith("pending-")).length} : {before_sequence:firstSequence};
   const {messages:items}=await productApi.messages(conversation.id,page);setMessages(previous=>mergeMessages(items,previous,conversation.id));setHasOlder(items.length===80);requestAnimationFrame(()=>{if(el)el.scrollTop+=el.scrollHeight-before;});}
  catch(e){setError(e instanceof Error?e.message:"Не удалось загрузить историю");}finally{olderGate.current=false;}
 }
 async function send(text:string,nonce:string,attached?:ChatAttachment){
  if(!active||sendGate.current)return;sendGate.current=true;setBusy(true);setError("");const pendingID=`pending-${nonce}`;setFailed(ids=>ids.filter(id=>id!==pendingID));scrollNext.current=true;
  setMessages(previous=>mergeMessages(previous,[{id:pendingID,conversation_id:conversation.id,author_id:dashboard.user.id,body:text,created_at:new Date().toISOString(),...(attached?{attachment:attached}:{})}],conversation.id));
  let sent=false;
  try{const fields=attached?.id?{[attached.kind==="file"?"file_id":attached.kind==="assignment"?"assignment_id":"lesson_id"]:attached.id}:{};const saved=await productApi.sendMessage(conversation.id,text,nonce,fields);sent=true;setMessages(previous=>mergeMessages(previous.filter(m=>m.id!==pendingID),[saved],conversation.id));await refreshChat();}
  catch(e){if(!sent)setFailed(ids=>[...new Set([...ids,pendingID])]);setError(sent?"Сообщение отправлено, но не удалось обновить список диалогов.":e instanceof Error?e.message:"Сообщение не отправлено");}finally{sendGate.current=false;setBusy(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){e.preventDefault();if(!active||(!body.trim()&&!attachment)||sendGate.current||removing)return;const text=body.trim(),attached=attachment??undefined;setBody("");setAttachment(null);setPicker(false);void send(text,crypto.randomUUID(),attached);}
 function togglePicker(){
  // Retain attachment-only drafts before an asynchronous upload can finish.
  setBody(body);setPicker(value=>!value);
 }
 async function removeAttachment(){if(removing||!attachment)return;setRemoving(true);try{if(attachment.kind==="file"&&attachment.id)await chatApi.remove(conversation.id,attachment.id);setAttachment(null);}catch(e){setError(e instanceof Error?e.message:"Не удалось убрать вложение");}finally{setRemoving(false);}}
 async function endRelation() {
  if (ending || !window.confirm("Завершить учебную связь? Диалог, вложения и работа над заданиями станут недоступны.")) return;
  setEnding(true);
  setError("");
  try {
   const relations = await productApi.relations();
   const relation = relations.find(item => item.tutor_id === conversation.tutor_id && item.student_id === conversation.student_id);
   if (!relation) throw new Error("Учебная связь недоступна.");
   await productApi.endRelation(relation.id);
   setBody("");
   await refreshChat();
  } catch (reason) {
   setError(reason instanceof Error ? reason.message : "Не удалось обновить учебную связь.");
  } finally {
   setEnding(false);
  }
 }
 const canEndRelation = (dashboard.user.role === "tutor" && dashboard.user.id === conversation.tutor_id) ||
  (dashboard.user.role === "student" && dashboard.user.id === conversation.student_id);
 const contactName = dashboard.user.role === "tutor" ? conversation.student_name : conversation.tutor_name;
 const image = receiptImage(attachment);
 function discardReceiptDraft(fileID: string) {
  setAttachment(current => current?.id === fileID ? null : current);
  void chatApi.remove(conversation.id, fileID).catch(() => {
   // It was never sent as a chat attachment. The existing expiry cleans up a draft that could not be discarded here.
  });
 }
 return <><header className="chat-head">
  <div className="chat-person"><span className="avatar">{contactName.slice(0, 1)}</span><span><h2>{contactName}</h2></span></div>
  <div className="chat-actions">
   <a className="button secondary" href="/calendar?view=day">Открыть календарь</a>
   {canEndRelation ? <button type="button" className="secondary" disabled={!active || ending} onClick={() => void endRelation()}>
    Завершить учебную связь
   </button> : null}
  </div>
 </header>
 <div className="message-feed" ref={feed} onScroll={()=>void markRead()} aria-live="polite" aria-busy={!loaded}>
  {!loaded?<p className="empty">Загружаем сообщения…</p>:null}{hasOlder&&loaded?<button type="button" className="secondary" onClick={()=>void loadOlder()}>Загрузить предыдущие</button>:null}{!messages.length&&loaded?<p className="empty">История пуста. Напишите первое сообщение.</p>:null}
  {loaded ? messages.map(message => {
   const own = message.author_id === dashboard.user.id;
   const pending = message.id.startsWith("pending-");
   const image = active && own && !pending ? receiptImage(message.attachment) : undefined;
   return <div key={message.id} className={own ? "bubble own" : "bubble"}>
    {message.body ? <p>{message.body}</p> : null}
    {message.attachment ? <ChatAttachmentView attachment={message.attachment} conversation={conversation.id} timezone={dashboard.user.timezone}
      pending={pending} onSendAsReceipt={image && onSendAsReceipt ? () => onSendAsReceipt(image) : undefined}/> : null}
    {pending ? failed.includes(message.id) ? <><small>Не отправлено</small><button type="button" className="secondary message-retry"
      disabled={!active || busy} onClick={() => void send(message.body, message.id.slice(8), message.attachment)}>Повторить отправку</button></>
      : <small role="status">Отправляем…</small> : <small>{formatTime(message.created_at, dashboard.user.timezone)}</small>}
   </div>;
  }) : null}
 </div>
 {error?<div className="message-error" role="alert"><p className="field-error">{error}</p><button type="button" className="secondary" onClick={reload}>Обновить переписку</button></div>:null}
 {picker?<ChatAttachmentPicker conversation={conversation.id} onClose={()=>setPicker(false)} onSelect={a=>{setAttachment(a);setPicker(false);}}/>:null}
 {attachment?<div className="chat-selected-attachment"><Icon name={attachment.kind==="file"?"attach":attachment.kind==="assignment"?"task":"book"}/><span>{attachment.title}</span>
  {image && onSendAsReceipt ? <button type="button" className="secondary" disabled={!active || busy || removing} onClick={() => onSendAsReceipt(image, () => discardReceiptDraft(image.id))}>Отправить как чек</button> : null}
  <button type="button" className="icon-button" disabled={busy||removing} title="Убрать вложение" aria-label="Убрать вложение" onClick={()=>void removeAttachment()}><Icon name="close"/></button></div>:null}
 <form className="composer composer-with-attachment" onSubmit={submit}><button type="button" className="icon-button" title="Добавить вложение" aria-label="Добавить вложение" disabled={!active||busy||Boolean(attachment)||removing} aria-expanded={picker} onClick={togglePicker}><Icon name="attach"/></button><textarea aria-label="Сообщение" value={body} onChange={e=>setBody(e.target.value)} disabled={!active} placeholder="Сообщение" rows={1} maxLength={4000}/><button className="send-button" type="submit" aria-label="Отправить сообщение" disabled={!active||busy||removing||(!body.trim()&&!attachment)}><Icon name="send"/></button></form></>;
}
