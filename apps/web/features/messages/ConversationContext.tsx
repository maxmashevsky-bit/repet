"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { chatApi, type ChatContext } from "../../shared/api/chat";
import { ApiError } from "../../shared/api/client";
import type { ChatFile } from "../../shared/api/types";
import { dateInTimeZone, formatDateTime } from "../../shared/lib/date";
import { Icon } from "../ui/Icon";
import { ContactAvatar } from "./ContactAvatar";
import { usePolling } from "./usePolling";

const statuses: Record<string, string> = {
  assigned: "Назначено", overdue: "Просрочено", revision: "На доработке", submitted: "На проверке", done: "Проверено",
};

export function ConversationContext({ id, name, role, timezone, teacher, family, onClose, onRemind, onReview, initial, initialUnavailable }: {
  onReview?: (assignment: string) => void;
  initial?: ChatContext; initialUnavailable?: boolean;
  id: string; name: string; role: string; timezone: string; teacher: boolean; family?: { student: string; isGuardian: boolean }; onClose?: () => void; onRemind?: (text: string) => void;
}) {
  const [context, setContext] = useState<ChatContext | undefined>(initial);
  const [error, setError] = useState(initialUnavailable ? "Не удалось загрузить информацию о чате." : "");
  const [expanded, setExpanded] = useState(false);
  const [pages, setPages] = useState<ChatContext[]>([]);
  const [loadingMore, setLoadingMore] = useState(false);
  const moreRequest = useRef<AbortController | null>(null);
  useEffect(() => () => moreRequest.current?.abort(), []);
  const reload = usePolling(async signal => {
    const next = await chatApi.context(id, undefined, signal);
    if (!signal.aborted) {
      setContext(next);
      setError("");
    }
  }, true, 12_000, reason => {
    if (reason instanceof ApiError && [401, 403, 404].includes(reason.status)) {
      moreRequest.current?.abort();
      setContext(undefined);
      setPages([]);
    }
    setError(reason instanceof Error ? reason.message : "Не удалось обновить информацию о чате");
  });
  const page = pages.at(-1) ?? context;
  const files = Array.from(new Map<string, ChatFile>([...(context?.files ?? []), ...pages.flatMap(item => item.files)]
    .map(file => [file.id, file])).values());
  const lesson = context?.lesson;
  const assignment = context?.assignment;
  const calendar = family?.isGuardian ? `/family/${family.student}?view=lessons` : "/calendar?view=day";

  async function loadMore() {
    if (!page?.has_more || !page.before_sequence || moreRequest.current) return;
    const controller = new AbortController();
    moreRequest.current = controller;
    setLoadingMore(true);
    try {
      const next = await chatApi.context(id, page.before_sequence, controller.signal);
      if (!controller.signal.aborted) setPages(current => [...current, next]);
    } catch (reason) {
      if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось загрузить файлы");
    } finally {
      if (!controller.signal.aborted) setLoadingMore(false);
      if (moreRequest.current === controller) moreRequest.current = null;
    }
  }

  return <>
    {onClose && <button className="messenger-icon context-close" type="button" aria-label="Закрыть информацию о чате" onClick={onClose}><Icon name="close" /></button>}
    <div className="chat-profile">
      <ContactAvatar name={name} />
      <h2>{name}</h2><small>{role}</small>
    </div>
    {error && <div className="chat-context-block" role="alert"><p className="field-error">{error}</p><button className="secondary" type="button" onClick={reload}>Обновить</button></div>}
    {!context && !error && <p className="empty" role="status">Загружаем информацию…</p>}
    {context && <>
      <section className="chat-context-block">
        <div className="chat-context-heading"><h3>Ближайшее занятие</h3><Link className="messenger-icon" href={calendar} aria-label="Открыть календарь"><Icon name="calendar" size={18}/></Link></div>
        {lesson ? <Link className="chat-lesson" href={family?.isGuardian ? `${calendar}&lesson=${lesson.id}` : `/calendar?view=day&date=${dateInTimeZone(lesson.starts_at, timezone)}&lesson=${lesson.id}`}>
          <strong>{formatDateTime(lesson.starts_at, timezone)}</strong><span>{lesson.title}</span>
          <small>{timezone} · {Math.round((Date.parse(lesson.ends_at) - Date.parse(lesson.starts_at)) / 60000)} мин</small>
        </Link> : <p className="chat-context-empty">Занятий пока нет</p>}
        {lesson && teacher && !family && onRemind && <button className="chat-text-button chat-reminder" type="button" onClick={() => {
          onRemind(`Напоминаю о занятии «${lesson.title}» ${formatDateTime(lesson.starts_at, timezone)} (${timezone}).`);
        }}>Подготовить напоминание</button>}
      </section>
      <section className="chat-context-block">
        <div className="chat-context-heading"><h3>Домашнее задание</h3></div>
        {assignment ? <div className="chat-homework">
          <small className={assignment.status === "done" ? "chat-status done" : "chat-status"}>
            <Icon name={assignment.status === "done" ? "check" : "clock"} size={14} />{statuses[assignment.status] ?? assignment.status}
          </small>
          <h3>{assignment.title}</h3>
          <small>До {formatDateTime(assignment.due_at, timezone)}</small>
          <Link className={teacher && assignment.status === "submitted" ? "chat-homework-link review" : "chat-homework-link"}
            href={assignment.kind === "text" ? `/tasks?task=${assignment.id}` : `/tasks/${assignment.id}`}
            onClick={event => {
              if (onReview && assignment.kind === "file" && !event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
                event.preventDefault();
                onReview(assignment.id);
              }
            }}>
            {teacher && assignment.status === "submitted" ? "Проверить работу" : "Открыть работу"}
          </Link>
        </div> : family ? family.isGuardian ? <Link className="chat-homework-link" href={`/family/${family.student}?view=assignments`}>Опубликованные отчёты</Link> : <p className="chat-context-empty">Опубликованные отчёты доступны в семейном кабинете</p> : <p className="chat-context-empty">Домашних заданий пока нет</p>}
      </section>
      <section className="chat-context-block">
        <div className="chat-context-heading"><h3>Файлы</h3>{(files.length > 3 || page?.has_more) &&
          <button type="button" className="chat-text-button" aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>{expanded ? "Свернуть" : "Все"}</button>}</div>
        {files.length ? <ul className="chat-context-files">{(expanded ? files : files.slice(0, 3)).map(file =>
          <li key={file.id}><a href={chatApi.download(id, file.id)} download={file.filename}>
            <span className="chat-file-icon"><Icon name="task" size={19}/></span>
            <span><strong>{file.filename}</strong><small>{Math.max(1, Math.ceil(file.size_bytes / 1024))} КБ</small></span>
            <Icon name="download" size={17} />
          </a></li>)}</ul> : <p className="chat-context-empty">Здесь будут файлы из переписки</p>}
        {expanded && page?.has_more && <button className="secondary" type="button" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? "Загружаем…" : "Ещё файлы"}</button>}
      </section>
    </>}
  </>;
}
