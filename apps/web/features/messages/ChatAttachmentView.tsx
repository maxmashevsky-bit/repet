"use client";

import { useEffect, useRef, useState } from "react";
import { chatApi, type ChatAssignmentPreview } from "../../shared/api/chat";
import type { ChatAttachment } from "../../shared/api/types";
import { formatDateTime } from "../../shared/lib/date";
import { Icon } from "../ui/Icon";

function PrivateImage({ url, name, type, thumbnail = false }: {
  url: string; name: string; type: string; thumbnail?: boolean;
}) {
  const box = useRef<HTMLSpanElement>(null);
  const [src, setSrc] = useState<string>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    let localURL: string | undefined;
    async function load() {
      const response = await fetch(url, { credentials: "same-origin", cache: "no-store", signal: controller.signal });
      if (!response.ok) throw new Error("Image unavailable");
      const bytes = await response.arrayBuffer();
      if (controller.signal.aborted) return;
      localURL = URL.createObjectURL(new Blob([bytes], { type }));
      setSrc(localURL);
    }
    const start = () => { void load().catch(() => { if (!controller.signal.aborted) setFailed(true); }); };
    let observer: IntersectionObserver | undefined;
    if (thumbnail && box.current) {
      observer = new IntersectionObserver(entries => {
        if (entries.some(entry => entry.isIntersecting)) {
          observer?.disconnect();
          start();
        }
      });
      observer.observe(box.current);
    } else {
      start();
    }
    return () => {
      observer?.disconnect();
      controller.abort();
      if (localURL) URL.revokeObjectURL(localURL);
    };
  }, [thumbnail, type, url]);

  return <span ref={box} className={thumbnail ? "chat-image-thumbnail" : "chat-image-full"}>
    {failed ? <span role={thumbnail ? undefined : "alert"}>Изображение недоступно</span> : src ?
      // eslint-disable-next-line @next/next/no-img-element -- private, in-memory chat attachment
      <img src={src} alt={thumbnail ? "" : name} onError={() => setFailed(true)} /> :
      thumbnail ? <Icon name="eye" size={23} /> : <span role="status">Загружаем изображение…</span>}
  </span>;
}

function ChatImage({ url, name, type, preview }: { url: string; name: string; type: string; preview?: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const element = dialog.current;
    if (visible && element && !element.open) element.showModal();
    return () => { if (element?.open) element.close(); };
  }, [visible]);

  return <>
    <button type="button" className={preview ? "secondary" : "chat-image-button"} aria-expanded={visible}
      aria-label="Посмотреть изображение" onClick={() => setVisible(true)}>
      {preview ? "Посмотреть изображение" : <PrivateImage url={url} name={name} type={type} thumbnail />}
    </button>
    {visible && <dialog ref={dialog} className="chat-image-dialog" aria-label="Изображение из чата"
      onCancel={event => {event.preventDefault(); setVisible(false);}}
      onClick={event => { if (event.target === event.currentTarget) setVisible(false); }}>
      <div>
        <div className="chat-image-dialog-head"><strong>{name}</strong>
          <button type="button" className="messenger-icon" aria-label="Скрыть изображение" onClick={() => setVisible(false)}><Icon name="close"/></button>
        </div>
        <PrivateImage url={url} name={name} type={type} />
      </div>
    </dialog>}
  </>;
}

export function ChatFilePreview({ file, conversation }: {
  file: NonNullable<ChatAttachment["file"]>; conversation: string;
}) {
  return ["image/jpeg", "image/png"].includes(file.content_type) &&
    <ChatImage url={chatApi.download(conversation, file.id)} name={file.filename} type={file.content_type} preview />;
}

function AssignmentPreview({ conversation, id, timezone }: { conversation: string; id: string; timezone: string }) {
  const [preview, setPreview] = useState<ChatAssignmentPreview>();
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    chatApi.assignment(conversation, id, controller.signal).then(result => {
      if (!controller.signal.aborted) setPreview(result);
    }).catch(reason => {
      if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось открыть задание");
    });
    return () => controller.abort();
  }, [conversation, id]);
  return <div className="chat-assignment-preview">
    {error ? <p className="field-error" role="alert">{error}</p> : preview ? <>
      <p>{preview.body || preview.title}</p><small>Срок: {formatDateTime(preview.due_at, timezone)}</small>
      <a className="button secondary" href={preview.kind === "text" ? `/tasks?task=${id}` : `/tasks/${id}`}>
        Перейти к заданию <Icon name="arrow" size={16}/>
      </a>
    </> : <p role="status">Загружаем задание…</p>}
  </div>;
}

export function ChatAttachmentView({ attachment, conversation, timezone, pending = false, onSendAsReceipt, onReview }: {
  attachment: ChatAttachment; conversation: string; timezone: string; pending?: boolean; onReview?: (assignment: string, attempt?: number) => void; onSendAsReceipt?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const { available, id, file, kind, title, homework_attempt: attempt } = attachment;
  if (!available || !id) return <p className="muted">Материал недоступен</p>;
  const download = chatApi.download(conversation, id);
  const image = !pending && file && ["image/jpeg", "image/png"].includes(file.content_type);
  return <div className="chat-attachment">
    {image && <ChatImage key={conversation + id} url={download} name={file.filename} type={file.content_type} />}
    <div className="chat-attachment-title"><Icon name={kind === "file" ? "attach" : kind === "assignment" ? "task" : "book"}/><strong>{title}</strong></div>
    {kind === "file" ? <>
      {file && <small>{Math.max(1, Math.ceil(file.size_bytes / 1024))} КБ</small>}
      {!pending && <button type="button" className="secondary" onClick={() => {
        const link = document.createElement("a");
        link.href = download;
        link.download = file?.filename ?? "Вложение";
        document.body.append(link);
        link.click();
        link.remove();
      }}>Скачать файл <Icon name="download" size={16}/></button>}
    </> : kind === "lesson" ? <a href={`/tasks/library/${id}`} className="button secondary" aria-disabled={pending}
      onClick={event => { if (pending) event.preventDefault(); }}>Открыть урок <Icon name="arrow" size={16}/></a> :
      attempt ? <a className="button secondary" href={`/tasks/${id}?attempt=${attempt}`} onClick={event => {
        if (onReview && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
          event.preventDefault();
          onReview(id, attempt);
        }
      }}>Открыть сдачу <Icon name="arrow" size={16}/></a> : <>
        <button type="button" className="secondary" disabled={pending} aria-expanded={open} onClick={() => setOpen(value => !value)}>
          {open ? "Свернуть задание" : "Посмотреть задание"}
        </button>
        {open && <AssignmentPreview key={conversation + id} conversation={conversation} id={id} timezone={timezone} />}
      </>}
    {onSendAsReceipt && kind === "file" && !pending && <button type="button" className="secondary" onClick={onSendAsReceipt}>Отправить как чек</button>}
  </div>;
}
