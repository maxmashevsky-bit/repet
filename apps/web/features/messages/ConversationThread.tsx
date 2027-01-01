"use client";
import { Fragment,useEffect,useRef,useState,type FormEvent } from "react";
import { productApi } from "../../shared/api/client";
import type { ChatAttachment,ChatFile,Conversation,ConversationMessages,Message,MessageQuote } from "../../shared/api/types";
import {chatApi} from "../../shared/api/chat";
import { dateInTimeZone, formatTime, todayISO } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { ConversationSearch } from "./ConversationSearch";
import { ContactAvatar } from "./ContactAvatar";
import { Icon } from "../ui/Icon";
import { usePolling } from "./usePolling";
import { mergeMessages, updateMessageReferences } from "./model.ts";
import {ChatAttachmentPicker} from "./ChatAttachmentPicker";
import {ChatAttachmentView, ChatFilePreview} from "./ChatAttachmentView";

function receiptImage(attachment?: ChatAttachment | null): ChatFile | undefined {
 const file = attachment?.file;
 if (attachment?.kind === "file" && attachment.available && file && ["image/png", "image/jpeg"].includes(file.content_type)) return file;
}

export function ConversationThread({conversation,body,setBody,active,compact,onBack,contextOpen,onContext,onSendAsReceipt,initial,onUnavailable,onReview,onChanged}:{
 conversation:Conversation;
 initial?: ConversationMessages;
 onUnavailable?: () => void;
 onReview?: (assignment: string, attempt?: number) => void;
 onChanged?: () => void;
 body:string;
 setBody:(body:string)=>void;
 active:boolean;
 compact?:boolean;
 onBack?:()=>void;
 contextOpen?:boolean;
 onContext?:()=>void;
 onSendAsReceipt?:(file:ChatFile, onSent?:()=>void)=>void;
}){
 const{dashboard,refreshChat}=useWorkspace();const[messages,setMessages]=useState<Message[]>(initial?.messages ?? []),[loaded,setLoaded]=useState(Boolean(initial)),[hasOlder,setHasOlder]=useState(initial?.messages.length === 80),[error,setError]=useState(""),[busy,setBusy]=useState(false),[failed,setFailed]=useState<string[]>([]);
 const[attachment,setAttachment]=useState<ChatAttachment|null>(null),[picker,setPicker]=useState(false),[removing,setRemoving]=useState(false);
 const [ending, setEnding] = useState(false);
 const feed=useRef<HTMLDivElement>(null),scrollNext=useRef(true),readSequence=useRef(0),readBusy=useRef(false),sendGate=useRef(false),olderGate=useRef(false);
 const cursor=useRef<number | undefined>(initial ? initial.messages.at(-1)?.sequence ?? 0 : undefined);
 const composer = useRef<HTMLTextAreaElement>(null);
 const olderRequest = useRef<AbortController | null>(null);
 const [newCount, setNewCount] = useState(0);
 const [atEnd, setAtEnd] = useState(true);
 const [emoji, setEmoji] = useState(false);
 const [notice, setNotice] = useState("");
 const [reply, setReply] = useState<MessageQuote>();
 const [searchOpen, setSearchOpen] = useState(false);
 const [pinnedHistory, setPinnedHistory] = useState<Message[]>();
 const [highlight, setHighlight] = useState<string>();
 const [peerRead, setPeerRead] = useState(initial?.peer_read_sequence ?? 0);
 const [muting, setMuting] = useState(false);
 const [muted, setMuted] = useState(Boolean(conversation.muted));
 const searchToggle = useRef<HTMLButtonElement>(null);
 const jumpRequest = useRef<AbortController | null>(null);
 const displayed = pinnedHistory ?? messages;
 useEffect(() => () => jumpRequest.current?.abort(), [active]);
 const menu = useRef<HTMLDetailsElement>(null);
 useEffect(() => {
  if (active && highlight) document.getElementById(`message-${highlight}`)?.scrollIntoView({ block: "center" });
 }, [active, highlight, pinnedHistory]);
 useEffect(() => () => olderRequest.current?.abort(), [active]);
 useEffect(() => {
  const input = composer.current;
  if (!input || !active) return;
  input.style.height = "auto";
  input.style.height = `${Math.min(input.scrollHeight, 120)}px`;
 }, [active, body]);

 function scrollToLatest() {
  if (pinnedHistory) { setPinnedHistory(undefined); scrollNext.current = true; setHighlight(undefined); }
  if (feed.current) feed.current.scrollTop = feed.current.scrollHeight;
  setAtEnd(true);
  setNewCount(0);
  void markRead();
 }

 function handleScroll() {
  const element = feed.current;
  if (!element) return;
  const bottom = element.scrollHeight - element.scrollTop - element.clientHeight < 32;
  setAtEnd(bottom);
  if (bottom && !pinnedHistory) setNewCount(0);
  void markRead();
 }
 const reload=usePolling(async signal=>{
  const previousCursor=cursor.current;
  const thread=await refreshChat(signal,{id:conversation.id,after:previousCursor});
  if(signal.aborted)return;
  if(!thread){
   cursor.current=undefined;
   setHasOlder(false);
   setMessages([]);
   setAttachment(null);
   setReply(undefined);
   setPinnedHistory(undefined);
   setSearchOpen(false);
   setBody("");
   onUnavailable?.();
   throw new Error("Диалог недоступен.");
  }
  const {messages:items,references}=thread;
  setPeerRead(thread.peer_read_sequence ?? 0);
  const latest=items.at(-1)?.sequence;
  if (previousCursor===undefined) setHasOlder(items.length===80);
  cursor.current=latest??previousCursor??0;
  if(items.length){
   const el=feed.current;
   scrollNext.current=!pinnedHistory&&(!loaded||Boolean(el&&el.scrollHeight-el.scrollTop-el.clientHeight<32));
   if (loaded && !scrollNext.current) setNewCount(count => count + items.filter(item => item.author_id !== dashboard.user.id).length);
  }
  if(items.length||references?.length){
   setMessages(previous=>updateMessageReferences(items.length ? mergeMessages(previous,items,conversation.id) : previous,references));
  }
  setLoaded(true);
  setError("");
 },active,5000,e=>{setError(e instanceof Error?e.message:"Не удалось обновить чат");setLoaded(true);});

 async function markRead(){
  const el = feed.current;
  if (!active || readBusy.current || !document.hasFocus() || document.visibilityState !== "visible" || !el) return;
  const bounds = el.getBoundingClientRect();
  const last = [...displayed].reverse().find(message => {
   if (message.author_id === dashboard.user.id || !message.sequence || message.sequence <= readSequence.current) return false;
   const box = document.getElementById(`message-${message.id}`)?.getBoundingClientRect();
   return box && box.bottom > bounds.top && box.top < bounds.bottom;
  });
  if (!last?.sequence) return;
  readBusy.current=true;
  try{await productApi.markMessagesRead(conversation.id,last.id);readSequence.current=last.sequence;await refreshChat();}
  catch(e){setError(e instanceof Error?e.message:"Не удалось отметить сообщения прочитанными");}finally{readBusy.current=false;}
 }
 useEffect(()=>{
  if(!active)return;
  if(scrollNext.current&&feed.current){feed.current.scrollTop=feed.current.scrollHeight;scrollNext.current=false;}
  const frame=requestAnimationFrame(()=>void markRead()),focus=()=>void markRead();window.addEventListener("focus",focus);document.addEventListener("visibilitychange",focus);return()=>{cancelAnimationFrame(frame);window.removeEventListener("focus",focus);document.removeEventListener("visibilitychange",focus);};
 });

 async function loadOlder(){if(olderGate.current)return;olderGate.current=true;
  const controller = new AbortController();
  olderRequest.current = controller;
  const el=feed.current,before=el?.scrollHeight??0;
  try{const firstSequence=displayed.find(message=>message.sequence!==undefined)?.sequence;
   const page=firstSequence===undefined ? {offset:messages.filter(message=>!message.id.startsWith("pending-")).length} : {before_sequence:firstSequence};
   const {messages:items}=await productApi.messages(conversation.id,page,controller.signal);if(controller.signal.aborted)return;
   if (pinnedHistory) {
    setHighlight(undefined);
    setPinnedHistory(previous => previous ? mergeMessages(items, previous, conversation.id) : previous);
   } else {
    setMessages(previous=>mergeMessages(items,previous,conversation.id));
    setHasOlder(items.length===80);
   }requestAnimationFrame(()=>{if(el)el.scrollTop+=el.scrollHeight-before;});}
  catch(e){if(!controller.signal.aborted)setError(e instanceof Error?e.message:"Не удалось загрузить историю");}finally{olderGate.current=false;olderRequest.current=null;}
 }
 async function send(text:string,nonce:string,attached?:ChatAttachment,quoted?:MessageQuote){
  if(!active||sendGate.current)return;sendGate.current=true;setBusy(true);setError("");const pendingID=`pending-${nonce}`;setFailed(ids=>ids.filter(id=>id!==pendingID));scrollNext.current=true;setPinnedHistory(undefined);setHighlight(undefined);
  setMessages(previous=>mergeMessages(previous,[{id:pendingID,conversation_id:conversation.id,author_id:dashboard.user.id,body:text,created_at:new Date().toISOString(),...(attached?{attachment:attached}:{}),reply:quoted}],conversation.id));
  let sent=false;
  try{const fields=attached?.id?{[attached.kind==="file"?"file_id":attached.kind==="assignment"?"assignment_id":"lesson_id"]:attached.id}:{};const saved=await productApi.sendMessage(conversation.id,text,nonce,{...fields,reply_to_id:quoted?.id});sent=true;setMessages(previous=>mergeMessages(previous.filter(m=>m.id!==pendingID),[saved],conversation.id));await refreshChat();onChanged?.();}
  catch(e){if(!sent)setFailed(ids=>[...new Set([...ids,pendingID])]);setError(sent?"Сообщение отправлено, но не удалось обновить список диалогов.":e instanceof Error?e.message:"Сообщение не отправлено");}finally{sendGate.current=false;setBusy(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){e.preventDefault();if(!active||(!body.trim()&&!attachment)||sendGate.current||removing)return;const text=body.trim(),attached=attachment??undefined;setBody("");setAttachment(null);setReply(undefined);setPicker(false);setEmoji(false);void send(text,crypto.randomUUID(),attached,reply);}
 function togglePicker(){
  setEmoji(false);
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
 const canEndRelation = !conversation.guardian_id && ((dashboard.user.role === "tutor" && dashboard.user.id === conversation.tutor_id) ||
  (dashboard.user.role === "student" && dashboard.user.id === conversation.student_id));
 const isGuardian = dashboard.user.id === conversation.guardian_id;
 const contactName = conversation.guardian_id && !isGuardian ? conversation.guardian_name ?? "Родитель" :
  dashboard.user.role === "tutor" && !isGuardian ? conversation.student_name : conversation.tutor_name;
 const role = conversation.guardian_id ? `${isGuardian ? "Преподаватель" : "Родитель"} · ${conversation.student_name}` :
  dashboard.user.role === "tutor" ? "Ученик" : "Преподаватель";
 const calendar = isGuardian ? `/family/${conversation.student_id}?view=lessons` : "/calendar?view=day";
 const image = receiptImage(attachment);
 function discardReceiptDraft(fileID: string) {
  setAttachment(current => current?.id === fileID ? null : current);
  void chatApi.remove(conversation.id, fileID).catch(() => {
   // It was never sent as a chat attachment. The existing expiry cleans up a draft that could not be discarded here.
  });
 }
 const timezone = dashboard.user.timezone;
 const day = (value: string) => dateInTimeZone(value, timezone);
 const formatDay = (value: string) => day(value) === todayISO(timezone) ? "Сегодня" :
  new Intl.DateTimeFormat("ru", { timeZone: timezone, day: "numeric", month: "long", year: "numeric" }).format(new Date(value));

 function closeSearch() {
  setSearchOpen(false);
  searchToggle.current?.focus();
 }

 async function jumpTo(match: MessageQuote) {
  closeSearch();
  jumpRequest.current?.abort();
  if (displayed.some(message => message.id === match.id)) {
   setHighlight(match.id);
   document.getElementById(`message-${match.id}`)?.scrollIntoView({ block: "center" });
   return;
  }
  const controller = new AbortController();
  jumpRequest.current = controller;
  try {
   const result = await productApi.messages(conversation.id, { through_sequence: match.sequence }, controller.signal);
   if (controller.signal.aborted) return;
   if (!result.messages.some(message => message.id === match.id)) throw new Error("Сообщение недоступно");
   scrollNext.current = false;
   setPinnedHistory(result.messages);
   setHighlight(match.id);
  } catch (reason) {
   if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось открыть сообщение");
  }
 }

 async function toggleMute() {
  if (muting) return;
  setMuting(true);
  try {
   const result = await chatApi.mute(conversation.id, !muted);
   setMuted(result.muted);
   onChanged?.();
   await refreshChat();
   setNotice(result.muted ? "Уведомления отключены" : "Уведомления включены");
  } catch (reason) {
   setError(reason instanceof Error ? reason.message : "Не удалось изменить уведомления");
  } finally {
   setMuting(false);
  }
 }

 function pickEmoji(value: string) {
  const input = composer.current;
  if (!input) return;
  const from = input.selectionStart, to = input.selectionEnd;
  const next = body.slice(0, from) + value + body.slice(to);
  if (next.length <= 4000) {
   setBody(next);
   requestAnimationFrame(() => { input.focus(); input.setSelectionRange(from + value.length, from + value.length); });
  }
  setEmoji(false);
 }

 return <><header className="chat-head">
  {compact && <button className="messenger-icon chat-back" type="button" aria-label="К диалогам" onClick={onBack}><Icon name="arrow" className="back" size={20}/></button>}
  <button className="chat-person" type="button" onClick={onContext} aria-label={`Информация о чате: ${contactName}`}>
   <ContactAvatar name={contactName} /><span><strong>{contactName}</strong><small>{role}</small></span>
  </button>
  <div className="chat-actions">
   <button ref={searchToggle} className="messenger-icon" type="button" aria-label="Поиск в переписке" aria-expanded={searchOpen}
    onClick={() => setSearchOpen(value => !value)}><Icon name="search" size={20}/></button>
   <button className="messenger-icon chat-info-toggle" type="button" aria-label="Информация о чате" aria-expanded={contextOpen} onClick={onContext}><Icon name="panel" size={20}/></button>
   <details className="messenger-menu" ref={menu} onKeyDown={event => {
    if (event.key === "Escape" && event.currentTarget.open) {
     event.currentTarget.open = false;
     event.currentTarget.querySelector("summary")?.focus();
    }
   }}><summary className="messenger-icon" aria-label="Действия с чатом"><Icon name="more" size={21}/></summary>
    <div className="messenger-menu-items">
     <a href={calendar}><Icon name="calendar" size={18}/>Открыть календарь</a>
     <button type="button" disabled={muting} onClick={() => void toggleMute()}><Icon name="bell" size={18}/>{muted ? "Включить уведомления" : "Отключить уведомления"}</button>
     {canEndRelation && <button type="button" disabled={!active || ending} onClick={() => {
      if (menu.current) menu.current.open = false;
      void endRelation();
     }}>Завершить учебную связь</button>}
    </div>
   </details>
  </div>
 </header>
 {active && searchOpen && <ConversationSearch id={conversation.id} onClose={closeSearch} onSelect={match => void jumpTo(match)} />}
 <div className="message-feed" ref={feed} onScroll={handleScroll} aria-busy={!loaded}>
  {!loaded?<p className="empty" role="status">Загружаем сообщения…</p>:null}
  {(pinnedHistory ? (pinnedHistory[0]?.sequence ?? 1) > 1 : hasOlder)&&loaded?<button type="button" className="secondary chat-older" onClick={()=>void loadOlder()}>Загрузить предыдущие</button>:null}
  {!messages.length&&loaded?<p className="empty">История пуста. Напишите первое сообщение.</p>:null}
  {loaded ? displayed.map((message, index) => {
   const own = message.author_id === dashboard.user.id;
   const pending = message.id.startsWith("pending-");
   const image = active && own && !pending ? receiptImage(message.attachment) : undefined;
   const previous = displayed[index - 1];
   const newDay = !previous || day(previous.created_at) !== day(message.created_at);
   return <Fragment key={message.id}>
    {newDay && <time className="chat-day" dateTime={day(message.created_at)}>{formatDay(message.created_at)}</time>}
    <div className={`chat-line${own ? " mine" : ""}${highlight === message.id ? " highlighted" : ""}`} id={`message-${message.id}`}>
     <div className={own ? "bubble own" : "bubble"}>
      {message.reply && <button className="chat-quote" type="button" onClick={() => void jumpTo(message.reply!)}
       disabled={pending}><strong>{message.reply.author_id === dashboard.user.id ? "Вы" : contactName}</strong><span>{message.reply.body || "Вложение"}</span></button>}
      {active && message.attachment ? <ChatAttachmentView onReview={onReview} attachment={message.attachment} conversation={conversation.id} timezone={timezone}
        pending={pending} onSendAsReceipt={image && onSendAsReceipt ? () => onSendAsReceipt(image) : undefined}/> : null}
      {message.body ? <p>{message.body}</p> : null}
      <small className="chat-stamp">
       {pending ? failed.includes(message.id) ? <>Не отправлено <button type="button" className="secondary message-retry"
         disabled={!active || busy} onClick={() => void send(message.body, message.id.slice(8), message.attachment, message.reply)}>Повторить отправку</button></>
        : <span role="status">Отправляем…</span> : <><time dateTime={message.created_at}>{formatTime(message.created_at, timezone)}</time>
         {own && <span aria-label={message.sequence && message.sequence <= peerRead ? "Прочитано" : "Отправлено"}
          title={message.sequence && message.sequence <= peerRead ? "Прочитано" : "Отправлено"}>
          {message.sequence && message.sequence <= peerRead ? "✓✓" : <Icon name="check" size={14}/>}
         </span>}</>}
      </small>
     </div>
     {!pending && <details className="messenger-menu chat-message-menu">
      <summary className="messenger-icon" aria-label="Действия с сообщением"><Icon name="more" size={18}/></summary>
      <div className="messenger-menu-items">
       {message.sequence && <button type="button" onClick={event => {
        const details = event.currentTarget.closest("details");
        if (details) details.open = false;
        setReply({ id: message.id, sequence: message.sequence!, author_id: message.author_id, body: Array.from(message.body).slice(0, 160).join("") });
        composer.current?.focus();
       }}>Ответить</button>}
       {message.body && <button type="button" onClick={event => {
       const details = event.currentTarget.closest("details");
       if (details) { details.open = false; details.querySelector("summary")?.focus(); }
       void navigator.clipboard.writeText(message.body).then(() => setNotice("Сообщение скопировано"), () => setNotice("Не удалось скопировать сообщение"));
      }}>Копировать текст</button>}</div>
     </details>}
    </div>
   </Fragment>;
  }) : null}
 </div>
 {(!atEnd || pinnedHistory) && <button type="button" className="chat-latest" onClick={scrollToLatest}>{newCount ? `Новые сообщения: ${newCount}` : "К последним сообщениям"} <Icon name="arrow" size={16}/></button>}
 <span className="sr-only" role="status">{notice}</span>
 {active && error?<div className="message-error" role="alert"><p className="field-error">{error}</p><button type="button" className="secondary" onClick={reload}>Обновить переписку</button></div>:null}
 {active && picker?<ChatAttachmentPicker conversation={conversation.id} filesOnly={Boolean(conversation.guardian_id)} onClose={()=>setPicker(false)} onSelect={a=>{setAttachment(a);setPicker(false);composer.current?.focus();}}/>:null}
 {attachment?<div className="chat-selected-attachment"><Icon name={attachment.kind==="file"?"attach":attachment.kind==="assignment"?"task":"book"}/><span>{attachment.title}</span>
  {active && image && <ChatFilePreview file={image} conversation={conversation.id}/>}
  {image && onSendAsReceipt ? <button type="button" className="secondary" disabled={!active || busy || removing} onClick={() => onSendAsReceipt(image, () => discardReceiptDraft(image.id))}>Отправить как чек</button> : null}
  <button type="button" className="messenger-icon" disabled={busy||removing} title="Убрать вложение" aria-label="Убрать вложение" onClick={()=>void removeAttachment()}><Icon name="close"/></button></div>:null}
 {reply && <div className="chat-selected-attachment chat-reply-draft">
  <span><strong>{reply.author_id === dashboard.user.id ? "Вы" : contactName}</strong>{reply.body || "Вложение"}</span>
  <button className="messenger-icon" type="button" aria-label="Отменить ответ" onClick={() => setReply(undefined)}><Icon name="close" size={18}/></button>
 </div>}
 <div className="chat-compose-area">
  {emoji && active && <div className="chat-emoji" role="group" aria-label="Эмодзи">{["😊", "🙂", "👍", "👏", "🎉", "💡", "✅", "❤️"].map(value =>
   <button className="messenger-icon" key={value} type="button" onClick={() => pickEmoji(value)}>{value}</button>)}</div>}
  <form className="composer composer-with-attachment" onSubmit={submit} onKeyDown={event => {
   if (event.key === "Escape") { setEmoji(false); setPicker(false); }
  }}><button type="button" className="messenger-icon" title="Добавить вложение" aria-label="Добавить вложение" disabled={!active||busy||Boolean(attachment)||removing} aria-expanded={picker} onClick={togglePicker}><Icon name="attach"/></button>
   <textarea ref={composer} aria-label="Сообщение" value={body} onChange={event => setBody(event.target.value)} disabled={!active} placeholder="Сообщение…" rows={1} maxLength={4000}
    onKeyDown={event => {
     if (!compact && !window.matchMedia("(pointer: coarse)").matches && event.key === "Enter" &&
       !event.shiftKey && !event.nativeEvent.isComposing && event.keyCode !== 229) {
      event.preventDefault();
      event.currentTarget.form?.requestSubmit();
     }
    }} />
   <button type="button" className="messenger-icon" aria-label="Эмодзи" aria-expanded={emoji} onClick={() => {setPicker(false);setEmoji(value => !value);}}><Icon name="smile"/></button>
   <button className="send-button" type="submit" aria-label="Отправить сообщение" disabled={!active||busy||removing||(!body.trim()&&!attachment)}><Icon name="send" size={20}/></button>
  </form>
 </div></>;
}
