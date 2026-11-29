"use client";

import { useEffect, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import Link from "next/link";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";
import { ConversationThread } from "./ConversationThread";
import { usePolling } from "./usePolling";

const compactChat = "(max-width: 820px)";

export function MessagesPage() {
  const { dashboard, refreshConversations } = useWorkspace();
  const search = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const [compact, setCompact] = useState(() => typeof window !== "undefined" && window.matchMedia(compactChat).matches);
  const selectedID = search.get("conversation");
  const firstConversation = dashboard.conversations[0]?.id;
  const [drafts, setDrafts] = useState<Record<string,string>>({});
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");

  const conversation = dashboard.conversations.find(item => item.id === selectedID);
  const showThread = compact && selectedID !== null;
  const teacher = dashboard.user.role === "tutor";
  const nameOf = (item: typeof dashboard.conversations[number]) => teacher ? item.student_name : item.tutor_name;
  const visible = dashboard.conversations.filter(item => nameOf(item).toLocaleLowerCase("ru").includes(query.trim().toLocaleLowerCase("ru")));

  useEffect(() => {
    if (typeof window === "undefined") return;
    const viewport = window.matchMedia(compactChat);
    function update(event: MediaQueryListEvent) { setCompact(event.matches); }
    viewport.addEventListener("change", update);
    return () => viewport.removeEventListener("change", update);
  }, []);

  useEffect(() => {
    if (compact || selectedID !== null || !firstConversation) return;
    const params = new URLSearchParams(search.toString());
    params.set("conversation", firstConversation);
    router.replace(`${pathname}?${params}`, {scroll: false});
  }, [compact, selectedID, firstConversation, pathname, router, search]);

  function selectConversation(id?: string) {
    const params = new URLSearchParams(search.toString());
    if (id) params.set("conversation", id);
    else params.delete("conversation");
    const query = params.toString();
    const openedID = id ?? conversation?.id;
    if (openedID) setDrafts(previous => openedID in previous ? previous : {...previous, [openedID]: ""});
    router.push(query ? `${pathname}?${query}` : pathname, {scroll: false});
  }
  usePolling(async signal=>{
    await refreshConversations(signal);
    if(!signal.aborted)setError("");
  },true,15000,err=>setError(err instanceof Error?err.message:"Не удалось обновить диалоги"));

  return (
    <section className={`messages-layout${teacher ? " with-context" : ""}${showThread ? " mobile-thread-open" : ""}`}>
      <div className="page-title full"><h1>Сообщения</h1></div>
      <aside className="panel dialog-list" hidden={showThread}>
        {error?<p className="field-error" role="alert">{error}</p>:null}
        <div className="heading-with-count"><h2>Диалоги</h2><span>{dashboard.conversations.length}</span></div>
        <label className="search-field"><Icon name="search" size={20} /><input aria-label="Поиск по диалогам" placeholder="Поиск" value={query} onChange={(event) => setQuery(event.target.value)} /></label>
        {visible.length === 0 ? <p className="empty" role="status">{dashboard.conversations.length ? "По этому запросу диалогов нет." : "Диалоги появятся после подтверждения связи."}</p> : visible.map(item => (
          <button key={item.id} type="button" title={nameOf(item)} aria-pressed={item.id === conversation?.id} className={item.id === conversation?.id ? "dialog-row active" : "dialog-row"} onClick={() => selectConversation(item.id)}>
            <span className="avatar small" aria-hidden="true">{nameOf(item).slice(0, 1)}</span>
            <span className="dialog-copy"><strong>{nameOf(item)}</strong><small>{item.last_message || "Нет сообщений"}</small></span>
            {item.unread_count?<em aria-label={`Непрочитанных сообщений: ${item.unread_count}`}>{item.unread_count>99?"99+":item.unread_count}</em>:null}
          </button>
        ))}
      </aside>
      <section className="panel chat-panel" aria-label="Активный чат" hidden={compact && !showThread}>
        {showThread ? <button className="chat-back secondary" type="button" onClick={() => selectConversation()}><Icon name="arrow" className="back" size={18} />К диалогам</button> : null}
        {dashboard.conversations.filter(item=>item.id===conversation?.id||item.id in drafts).map(item=><div key={item.id} className="conversation-thread" hidden={item.id!==conversation?.id}><ConversationThread active={item.id===conversation?.id} conversation={item} body={drafts[item.id]??""} setBody={body=>setDrafts(previous=>({...previous,[item.id]:body}))}/></div>)}
        {!conversation ? <p className="empty">{selectedID !== null ? "Диалог недоступен." : "Нет доступных диалогов."}</p> : null}
      </section>
      {teacher && conversation ? (
        <aside className="panel student-context">
          <h2>Об ученике</h2>
          <strong>{conversation.student_name}</strong>
          <Link className="inline-link" href="/tasks">Открыть задания</Link>
        </aside>
      ) : null}
    </section>
  );
}
