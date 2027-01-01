"use client";

import { useEffect, useRef, useState, type FormEvent } from "react";
import { chatApi } from "../../shared/api/chat";
import type { MessageQuote } from "../../shared/api/types";
import { Icon } from "../ui/Icon";

export function ConversationSearch({ id, onClose, onSelect }: {
  id: string; onClose: () => void; onSelect: (match: MessageQuote) => void;
}) {
  const request = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<MessageQuote[]>();
  const [before, setBefore] = useState<number>();
  const [error, setError] = useState("");
  const [waiting, setWaiting] = useState(false);

  useEffect(() => {
    input.current?.focus();
    return () => request.current?.abort();
  }, []);

  async function search(term: string, cursor?: number) {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setWaiting(true);
    setError("");
    if (!cursor) {
      setQuery(term);
      setResults(undefined);
      setBefore(undefined);
    }
    try {
      const result = await chatApi.search(id, term, cursor, controller.signal);
      if (controller.signal.aborted) return;
      setResults(previous => cursor ? [...(previous ?? []), ...result.messages] : result.messages);
      setBefore(result.before_sequence);
    } catch (reason) {
      if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось выполнить поиск");
    } finally {
      if (!controller.signal.aborted) setWaiting(false);
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    if (text.trim()) void search(text.trim());
  }

  return <section className="conversation-search" aria-label="Поиск в переписке"
    onKeyDown={event => { if (event.key === "Escape") { event.stopPropagation(); onClose(); } }}>
    <form onSubmit={submit}>
      <input ref={input} aria-label="Текст сообщения" placeholder="Поиск в переписке" value={text}
        maxLength={120} onChange={event => setText(event.currentTarget.value)} />
      <button className="messenger-icon" type="submit" aria-label="Найти сообщение" disabled={!text.trim()}><Icon name="search" size={18}/></button>
      <button className="messenger-icon" type="button" aria-label="Закрыть поиск" onClick={onClose}><Icon name="close" size={18}/></button>
    </form>
    {error && <p className="field-error" role="alert">{error}</p>}
    {waiting && <p role="status">Ищем сообщения…</p>}
    {!!results?.length && <ul aria-label="Результаты поиска">{results.map(match =>
      <li key={match.id}><button type="button" onClick={() => onSelect(match)}>{match.body}</button></li>)}</ul>}
    {results?.length === 0 && !waiting && <p role="status">{before ? "В просмотренной части совпадений нет" : "Сообщения не найдены"}</p>}
    {before && <button className="chat-text-button" type="button" disabled={waiting} onClick={() => void search(query, before)}>Искать раньше</button>}
  </section>;
}
