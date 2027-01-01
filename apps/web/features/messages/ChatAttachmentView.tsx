"use client";
import {useEffect, useRef, useState} from "react";
import {chatApi,type ChatAssignmentPreview} from "../../shared/api/chat";
import type {ChatAttachment} from "../../shared/api/types";
import {formatDateTime} from "../../shared/lib/date";
import {Icon} from "../ui/Icon";

function ChatImage({ url, name, type }: { url: string; name: string; type: string }) {
  const [visible, setVisible] = useState(false);
  const [failed, setFailed] = useState(false);
  const image = useRef<HTMLImageElement>(null);

  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    let localURL: string | undefined;
    async function load() {
      const response = await fetch(url, { credentials: "include", cache: "no-store", signal: controller.signal });
      if (!response.ok) throw new Error("Image unavailable");
      // Only normalized PNG/JPEG files have a preview. The API may serve them as downloads.
      const bytes = await response.arrayBuffer();
      if (controller.signal.aborted || !image.current) return;
      localURL = URL.createObjectURL(new Blob([bytes], { type }));
      image.current.src = localURL;
    }
    load().catch(() => { if (!controller.signal.aborted) setFailed(true); });
    return () => {
      controller.abort();
      if (localURL) URL.revokeObjectURL(localURL);
    };
  }, [visible, url, type]);

  return <>
    <button type="button" className="secondary" aria-expanded={visible}
      onClick={() => { setFailed(false); setVisible(!visible); }}>
      {visible ? "Скрыть изображение" : "Посмотреть изображение"}
    </button>
    {visible && (failed ? <p role="alert">Изображение недоступно. Обновите переписку.</p> :
      // eslint-disable-next-line @next/next/no-img-element -- private, in-memory chat attachment
      <img ref={image} alt={name} onError={() => setFailed(true)}
        style={{ maxWidth: "100%", maxHeight: "65vh", objectFit: "contain" }} />)}
  </>;
}

export function ChatAttachmentView({attachment:a,conversation,timezone,pending=false,onSendAsReceipt}:{attachment:ChatAttachment;conversation:string;timezone:string;pending?:boolean;onSendAsReceipt?:()=>void}){
 const[preview,setPreview]=useState<ChatAssignmentPreview|null>(null),[open,setOpen]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState("");
 if(!a.available||!a.id)return <p className="muted">Вложение больше недоступно</p>;
 const id=a.id;
 async function show(){setOpen(v=>!v);if(preview||busy||open)return;setBusy(true);setError("");try{setPreview(await chatApi.assignment(conversation,id));}catch(e){setError(e instanceof Error?e.message:"Не удалось открыть задание");}finally{setBusy(false);}}
 async function download(){if(busy)return;setBusy(true);setError("");try{const res=await fetch(chatApi.download(conversation,id),{credentials:"include",cache:"no-store"});if(!res.ok)throw new Error("Файл недоступен. Обновите переписку.");const url=URL.createObjectURL(await res.blob()),link=document.createElement("a");link.href=url;link.download=a.file?.filename||"Вложение";document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);}catch(e){setError(e instanceof Error?e.message:"Не удалось скачать файл");}finally{setBusy(false);}}
 return <div className="chat-attachment"><div className="chat-attachment-title"><Icon name={a.kind==="file"?"attach":a.kind==="assignment"?"task":"book"}/><strong>{a.title}</strong></div>
 {a.kind==="file"?<><small>{a.file?`${Math.max(1,Math.ceil(a.file.size_bytes/1024))} КБ`:null}</small><button type="button" className="secondary" disabled={pending||busy} onClick={()=>void download()}>{busy?"Загрузка…":"Скачать файл"}</button></>:a.kind==="lesson"?<a href={`/tasks/library/${id}`} className="button secondary" aria-disabled={pending} onClick={e=>{if(pending)e.preventDefault();}}>Открыть урок <Icon name="arrow" size={16}/></a>:a.homework_attempt?<a className="button secondary" href={`/tasks/${id}?attempt=${a.homework_attempt}`}>Открыть сдачу <Icon name="arrow" size={16}/></a>:<><button type="button" className="secondary" disabled={pending} aria-expanded={open} onClick={()=>void show()}>{open?"Свернуть задание":"Посмотреть задание"}</button>{open?<div className="chat-assignment-preview">{busy?<p role="status">Загружаем задание…</p>:preview?<><p>{preview.body||preview.title}</p><small>Срок: {formatDateTime(preview.due_at,timezone)}</small><a className="button secondary" href={preview.kind!=="text"?`/tasks/${id}`:`/tasks?task=${id}`}>Перейти к заданию <Icon name="arrow" size={16}/></a></>:null}</div>:null}</>}
 {a.kind === "file" && !pending && a.file && ["image/jpeg", "image/png"].includes(a.file.content_type) &&
   <ChatImage key={conversation + id} url={chatApi.download(conversation, id)} name={a.file.filename} type={a.file.content_type} />}
 {onSendAsReceipt && a.kind === "file" && !pending ? <button type="button" className="secondary" onClick={onSendAsReceipt}>Отправить как чек</button> : null}
 {error?<p className="field-error" role="alert">{error}</p>:null}</div>;
}
