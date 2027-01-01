"use client";

import { useEffect, useRef, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { dateInTimeZone, formatTime, todayISO } from "../../shared/lib/date";
import { ContactAvatar } from "./ContactAvatar";
import { ConversationContext } from "./ConversationContext";
import { chatApi } from "../../shared/api/chat";
import type { ChatFile } from "../../shared/api/types";
import { useWorkspace } from "../app-shell/AppShell";
import { FamilyReceiptDialog, type AttachedReceipt } from "../family/FamilyPayments";
import { guardianChildren } from "../family/guardian-access";
import { Icon } from "../ui/Icon";
import { ConversationThread } from "./ConversationThread";
import { usePolling } from "./usePolling";

const compactChat = "(max-width: 760px)";
const overlayContext = "(max-width: 1160px)";

export function MessagesPage() {
  const { dashboard } = useWorkspace();
  return <AccountMessages key={dashboard.user.id} />;
}

export function AccountMessages() {
  const { dashboard, refreshChat } = useWorkspace();
  const search = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const [compact, setCompact] = useState(() => typeof window !== "undefined" && window.matchMedia(compactChat).matches);
  const selectedID = search.get("conversation");
  const firstConversation = dashboard.conversations[0]?.id;
  const [drafts, setDrafts] = useState<Record<string,string>>({});
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [guardianAccount, setGuardianAccount] = useState<string>();
  const [overlay, setOverlay] = useState(() => typeof window !== "undefined" && window.matchMedia(overlayContext).matches);
  const [drawerID, setDrawerID] = useState<string>();
  const [hideContext, setHideContext] = useState(false);
  const listInput = useRef<HTMLInputElement>(null);
  const drawer = useRef<HTMLDialogElement>(null);
  const [receipt, setReceipt] = useState<{ attached?: AttachedReceipt; onSent?: () => void }>();
  const accountID = dashboard.user.id;
  const timezone = dashboard.user.timezone;
  const canSendReceipt = guardianAccount === accountID;

  const conversation = dashboard.conversations.find(item => item.id === selectedID);
  const showThread = compact && selectedID !== null;
  const teacher = dashboard.user.role === "tutor";
  const nameOf = (item: typeof dashboard.conversations[number]) => teacher ? item.student_name : item.tutor_name;
  const visible = dashboard.conversations.filter(item => nameOf(item).toLocaleLowerCase("ru").includes(query.trim().toLocaleLowerCase("ru")));
  const drawerOpen = overlay && Boolean(conversation && drawerID === conversation.id);
  const contextOpen = overlay ? drawerOpen : !hideContext;
  const contactRole = teacher ? "Ученик" : "Преподаватель";

  function dialogTime(value: string) {
    return dateInTimeZone(value, timezone) === todayISO(timezone)
      ? formatTime(value, timezone)
      : new Intl.DateTimeFormat("ru", { timeZone: timezone, day: "numeric", month: "short" }).format(new Date(value));
  }

  function toggleContext() {
    if (overlay) setDrawerID(drawerOpen ? undefined : conversation?.id);
    else setHideContext(value => !value);
  }
  useEffect(() => {
    const element = drawer.current;
    if (drawerOpen && element && !element.open) element.showModal();
    return () => { if (element?.open) element.close(); };
  }, [drawerOpen]);
  useEffect(() => {
    const allowed = new Set(dashboard.conversations.map(item => item.id));
    if (Object.keys(drafts).some(id => !allowed.has(id))) {
      setDrafts(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => allowed.has(id))));
    }
  }, [dashboard.conversations, drafts]);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const viewport = window.matchMedia(compactChat);
    const panelViewport = window.matchMedia(overlayContext);
    function update(event: MediaQueryListEvent) { setCompact(event.matches); }
    function updatePanel(event: MediaQueryListEvent) { setOverlay(event.matches); setDrawerID(undefined); }
    viewport.addEventListener("change", update);
    panelViewport.addEventListener("change", updatePanel);
    return () => {
      viewport.removeEventListener("change", update);
      panelViewport.removeEventListener("change", updatePanel);
    };
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    guardianChildren(accountID, signal, true).then(children => {
      if (!signal.aborted) setGuardianAccount(children.size > 0 ? accountID : undefined);
    }).catch(() => {
      if (!signal.aborted) setGuardianAccount(undefined);
    });
    return () => controller.abort();
  }, [accountID]);

  useEffect(() => {
    if (compact || selectedID !== null || !firstConversation) return;
    const params = new URLSearchParams(search.toString());
    params.set("conversation", firstConversation);
    router.replace(`${pathname}?${params}`, {scroll: false});
  }, [compact, selectedID, firstConversation, pathname, router, search]);

  function selectConversation(id?: string) {
    setDrawerID(undefined);
    const params = new URLSearchParams(search.toString());
    if (id) params.set("conversation", id);
    else params.delete("conversation");
    const query = params.toString();
    const openedID = id ?? conversation?.id;
    if (openedID) setDrafts(previous => openedID in previous ? previous : {...previous, [openedID]: ""});
    router.push(query ? `${pathname}?${query}` : pathname, {scroll: false});
  }
  const reload = usePolling(async signal => {
    await refreshChat(signal);
    if (!signal.aborted) setError("");
  }, !conversation, 15_000, err => setError(err instanceof Error ? err.message : "Не удалось обновить диалоги"), false);

  function openAttachedReceipt(conversationID: string, file: ChatFile, onSent?: () => void) {
    setReceipt({onSent, attached: {name: file.filename, async load() {
      if (file.size_bytes > 512 * 1024) throw new Error("Для чека подойдёт PNG или JPEG размером до 512 КБ.");
      const response = await fetch(chatApi.download(conversationID, file.id), {credentials: "same-origin", cache: "no-store"});
      if (!response.ok) throw new Error("Изображение больше недоступно. Прикрепите чек заново.");
      const blob = await response.blob();
      return new File([blob], file.filename, {type: blob.type});
    }}});
  }

  const context = conversation && <ConversationContext key={conversation.id} id={conversation.id}
    name={nameOf(conversation)} role={contactRole} timezone={timezone} teacher={teacher}
    onClose={overlay ? () => setDrawerID(undefined) : undefined} />;

  return (
    <section className={`messages-layout${!overlay && contextOpen && conversation ? " with-context" : ""}${showThread ? " mobile-thread-open" : ""}`}>
      <aside className="dialog-list" hidden={showThread}>
        <div className="dialog-list-top">
          <div className="dialog-list-heading"><h1>Сообщения</h1>
            {canSendReceipt ? <button type="button" className="chat-text-button" onClick={() => setReceipt({})}>Отправить чек</button> : null}
          </div>
          <label className="search-field"><Icon name="search" size={18} /><input ref={listInput} aria-label="Поиск по диалогам" placeholder="Поиск по диалогам" value={query} onChange={(event) => setQuery(event.target.value)} /></label>
        </div>
        <div className="dialog-list-scroll">
          {!conversation && error ? <div className="chat-list-error" role="alert"><p className="field-error">{error}</p><button className="secondary" type="button" onClick={reload}>Обновить диалоги</button></div> : null}
          {visible.length === 0 ? <p className="empty" role="status">{dashboard.conversations.length ? "По этому запросу диалогов нет." : "Диалоги появятся после подтверждения связи."}</p> : visible.map(item => (
            <button key={item.id} type="button" title={nameOf(item)} aria-pressed={item.id === conversation?.id} className={item.id === conversation?.id ? "dialog-row active" : "dialog-row"} onClick={() => selectConversation(item.id)}>
              <ContactAvatar name={nameOf(item)} />
              <span className="dialog-copy">
                <span className="dialog-copy-row"><strong>{nameOf(item)}</strong>{item.last_message_at && <time dateTime={item.last_message_at}>{dialogTime(item.last_message_at)}</time>}</span>
                <span className="dialog-copy-row">
                  {drafts[item.id]?.trim() && <span className="draft-label">Черновик</span>}
                  <small>{drafts[item.id]?.trim() || item.last_message || "Нет сообщений"}</small>
                  {item.unread_count ? <em aria-label={`Непрочитанных сообщений: ${item.unread_count}`}>{item.unread_count > 99 ? "99+" : item.unread_count}</em> : null}
                </span>
              </span>
            </button>
          ))}
        </div>
      </aside>
      <section className="chat-panel" aria-label="Активный чат" hidden={compact && !showThread}>
        {showThread && !conversation && <button className="chat-back secondary" type="button" onClick={() => selectConversation()}>К диалогам</button>}
        {dashboard.conversations.filter(item => item.id === conversation?.id || item.id in drafts).map(item =>
          <div key={item.id} className="conversation-thread" hidden={item.id !== conversation?.id}>
            <ConversationThread active={item.id === conversation?.id} conversation={item}
              body={drafts[item.id] ?? ""} setBody={body => setDrafts(previous => ({...previous, [item.id]: body}))}
              compact={compact} onBack={() => selectConversation()} contextOpen={contextOpen} onContext={toggleContext}
              onSendAsReceipt={canSendReceipt ? (file, onSent) => openAttachedReceipt(item.id, file, onSent) : undefined} />
          </div>)}
        {!conversation ? <p className="empty">{selectedID !== null ? "Диалог недоступен." : "Нет доступных диалогов."}</p> : null}
      </section>
      {!overlay && contextOpen && conversation && <aside className="student-context" aria-label="Информация о чате">{context}</aside>}
      {drawerOpen && <dialog ref={drawer} className="chat-context-drawer" aria-label="Информация о чате"
        onCancel={event => { event.preventDefault(); setDrawerID(undefined); }}
        onClick={event => { if (event.target === event.currentTarget) setDrawerID(undefined); }}>
        <div className="student-context">{context}</div>
      </dialog>}
      {canSendReceipt && receipt ? <FamilyReceiptDialog accountID={accountID} attached={receipt.attached}
        onClose={() => setReceipt(undefined)} onSent={receipt.onSent}/> : null}
    </section>
  );
}
