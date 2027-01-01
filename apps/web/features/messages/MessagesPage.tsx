"use client";

import { useEffect, useRef, useState } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { dateInTimeZone, formatTime, todayISO } from "../../shared/lib/date";
import { ContactAvatar } from "./ContactAvatar";
import { ConversationContext } from "./ConversationContext";
import { chatApi, type GuardianChatContact, type MessagesPageData } from "../../shared/api/chat";
import { ApiError } from "../../shared/api/client";
import type { ChatFile, Conversation } from "../../shared/api/types";
import { useWorkspace } from "../app-shell/AppShell";
import { FamilyReceiptDialog, type AttachedReceipt } from "../family/FamilyPayments";
import { guardianChildren } from "../family/guardian-access";
import { Icon } from "../ui/Icon";
import { HomeworkReviewDialog } from "./HomeworkReviewDialog";
import { ConversationThread } from "./ConversationThread";
import { usePolling } from "./usePolling";

const compactChat = "(max-width: 760px)";
const overlayContext = "(max-width: 1160px)";

export function MessagesPage({ pageRead }: { pageRead: boolean }) {
  const { dashboard } = useWorkspace();
  return <AccountMessages key={dashboard.user.id} pageRead={pageRead} />;
}

export function AccountMessages({ pageRead = false }: { pageRead?: boolean }) {
  const { dashboard, refreshChat, requestInWorkspace } = useWorkspace();
  const search = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const [compact, setCompact] = useState(() => typeof window !== "undefined" && window.matchMedia(compactChat).matches);
  const selectedID = search.get("conversation");

  const [drafts, setDrafts] = useState<Record<string,string>>({});
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [guardianAccount, setGuardianAccount] = useState<string>();
  const [overlay, setOverlay] = useState(() => typeof window !== "undefined" && window.matchMedia(overlayContext).matches);
  const [drawerID, setDrawerID] = useState<string>();
  const [hideContext, setHideContext] = useState(false);
  const contactsDialog = useRef<HTMLDialogElement>(null);
  const started = useRef<AbortController | null>(null);
  const [contacts, setContacts] = useState<GuardianChatContact[]>([]);
  const [contactsError, setContactsError] = useState("");
  const [contactSearch, setContactSearch] = useState("");
  const [contactPages, setContactPages] = useState<string[]>([]);
  const [searchedContacts, setSearchedContacts] = useState<{ contacts: GuardianChatContact[]; next_cursor?: string }>();
  const [searchContactsError, setSearchContactsError] = useState("");
  const [contactsOpen, setContactsOpen] = useState(false);
  const [cursors, setCursors] = useState<string[]>([]);
  const [page, setPage] = useState<{ key: string; data: MessagesPageData }>();
  const [visited, setVisited] = useState<Record<string, Conversation>>({});
  const [review, setReview] = useState<{ conversation: string; assignment: string; attempt?: number }>();
  const [selection, setSelection] = useState<{ id: string; data: MessagesPageData }>();
  const [filter, setFilter] = useState<"all" | "student" | "guardian">("all");
  const [starting, setStarting] = useState(false);
  useEffect(() => () => started.current?.abort(), []);
  useEffect(() => {
    const element = contactsDialog.current;
    if (contactsOpen && element && !element.open) element.showModal();
    return () => { if (element?.open) element.close(); };
  }, [contactsOpen]);
  const drawer = useRef<HTMLDialogElement>(null);
  const [receipt, setReceipt] = useState<{ attached?: AttachedReceipt; onSent?: () => void; conversationID?: string }>();
  const accountID = dashboard.user.id;
  const timezone = dashboard.user.timezone;
  const canSendReceipt = guardianAccount === accountID;

  const pageKey = JSON.stringify([query, filter, cursors.at(-1)]);
  const pageKeyRef = useRef(pageKey);
  useEffect(() => { pageKeyRef.current = pageKey; }, [pageKey]);
  const activePage = page?.key === pageKey ? page.data : undefined;
  const activeSelection = selection && selection.id === selectedID ? selection.data : undefined;
  const conversation = pageRead ? activeSelection?.selected : dashboard.conversations.find(item => item.id === selectedID);
  const items = pageRead ? activePage?.conversations ?? [] : dashboard.conversations;
  const firstConversation = items[0]?.id;
  const showThread = compact && selectedID !== null;
  const teacher = dashboard.user.role === "tutor";
  const nameOf = (item: Conversation) => item.guardian_id
    ? item.tutor_id === accountID ? item.guardian_name ?? "Родитель" : item.tutor_name
    : teacher ? item.student_name : item.tutor_name;
  const hasGuardianChats = teacher && (filter !== "all" || contacts.length > 0 || items.some(item => item.guardian_id));
  const visible = pageRead ? items : items.filter(item => {
    if (hasGuardianChats && filter !== "all" && (filter === "guardian") !== Boolean(item.guardian_id)) return false;
    return `${nameOf(item)} ${item.guardian_id ? item.student_name : ""}`.toLocaleLowerCase("ru").includes(query.trim().toLocaleLowerCase("ru"));
  });
  const drawerOpen = overlay && Boolean(conversation && drawerID === conversation.id);
  const contextOpen = overlay ? drawerOpen : !hideContext;
  const contactRole = conversation?.guardian_id
    ? `${conversation.tutor_id === accountID ? "Родитель" : "Преподаватель"} · ${conversation.student_name}`
    : teacher ? "Ученик" : "Преподаватель";
  const receiptConversation = receipt?.conversationID && (pageRead ? conversation?.id === receipt.conversationID && conversation : items.find(item => item.id === receipt.conversationID));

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
  const allowed = new Set(dashboard.conversations.map(item => item.id));
  if (!pageRead && Object.keys(drafts).some(id => !allowed.has(id))) {
    setDrafts(Object.fromEntries(Object.entries(drafts).filter(([id]) => allowed.has(id))));
  }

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
    setReview(undefined);
    setDrawerID(undefined);
    const params = new URLSearchParams(search.toString());
    if (id) params.set("conversation", id);
    else params.delete("conversation");
    const query = params.toString();
    const openedID = id ?? conversation?.id;
    if (openedID) setDrafts(previous => openedID in previous ? previous : {...previous, [openedID]: ""});
    router.push(query ? `${pathname}?${query}` : pathname, {scroll: false});
  }
  useEffect(() => {
    if (!pageRead) return;
    const controller = new AbortController();
    const [term, kind, cursor] = JSON.parse(pageKey) as [string, string, string | null];
    const params = new URLSearchParams({ q: term });
    if (kind !== "all") params.set("kind", kind);
    if (cursor) params.set("cursor", cursor);
    const handle = window.setTimeout(() => {
      void requestInWorkspace(() => chatApi.page(params, controller.signal), controller.signal).then(data => {
        if (!controller.signal.aborted) { setPage({ key: pageKey, data }); setError(""); }
      }).catch(reason => {
        if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось загрузить диалоги");
      });
    }, term ? 180 : 0);
    return () => { window.clearTimeout(handle); controller.abort(); };
  }, [pageKey, pageRead, requestInWorkspace]);

  useEffect(() => {
    if (!pageRead || !selectedID) return;
    const controller = new AbortController();
    const params = new URLSearchParams({ conversation: selectedID, history: "1" });
    void requestInWorkspace(() => chatApi.page(params, controller.signal), controller.signal).then(data => {
      if (!controller.signal.aborted) {
        setSelection({ id: selectedID, data });
        const selected = data.selected;
        if (selected) setVisited(previous => ({ ...previous, [selectedID]: selected }));
        else setVisited(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => id !== selectedID)));
        if (!data.selected) setDrafts(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => id !== selectedID)));
      }
    }).catch(reason => {
      if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : "Не удалось открыть диалог");
    });
    return () => controller.abort();
  }, [pageRead, selectedID, requestInWorkspace]);

  function revokeVisibleConversation(id: string) {
    if (!pageRead) return;
    setSelection(previous => previous?.id === id ? { id, data: { conversations: [] } } : previous);
    setPage(previous => previous && { ...previous, data: { ...previous.data, conversations: previous.data.conversations.filter(item => item.id !== id) } });
    setDrafts(previous => Object.fromEntries(Object.entries(previous).filter(([key]) => key !== id)));
    setReceipt(previous => previous?.conversationID === id ? undefined : previous);
    setVisited(previous => Object.fromEntries(Object.entries(previous).filter(([key]) => key !== id)));
  }

  const reload = usePolling(async signal => {
    if (pageRead) {
      const params = new URLSearchParams({ q: query });
      if (filter !== "all") params.set("kind", filter);
      if (cursors.at(-1)) params.set("cursor", cursors.at(-1)!);
      const data = await requestInWorkspace(() => chatApi.page(params, signal), signal);
      if (!signal.aborted && pageKeyRef.current === pageKey) setPage({ key: pageKey, data });
    } else await refreshChat(signal);
    if (!signal.aborted) setError("");
  }, pageRead || !conversation, 15_000, err => {
    if (pageRead && err instanceof ApiError && [401, 403, 404].includes(err.status)) setPage(undefined);
    setError(err instanceof Error ? err.message : "Не удалось обновить диалоги");
  }, false);

  const reloadContacts = usePolling(async signal => {
    const data = await chatApi.guardianContacts(signal);
    if (!signal.aborted) { setContacts(data.contacts); setContactsError(""); }
  }, true, 30_000, reason => {
    setContacts([]);
    setContactsError(reason instanceof Error ? reason.message : "Не удалось загрузить контакты.");
  });
  useEffect(() => {
    if (!pageRead || !contactsOpen) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      void requestInWorkspace(() => chatApi.searchGuardianContacts(contactSearch, contactPages.at(-1), controller.signal), controller.signal)
        .then(data => { if (!controller.signal.aborted) { setSearchedContacts(data); setSearchContactsError(""); } })
        .catch(reason => {
          if (!controller.signal.aborted) {
            setSearchedContacts(undefined);
            setSearchContactsError(reason instanceof Error ? reason.message : "Не удалось загрузить семейные контакты.");
          }
        });
    }, contactSearch ? 180 : 0);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [contactSearch, contactPages, contactsOpen, pageRead, requestInWorkspace]);
  async function startGuardianChat(grantID: string) {
    if (started.current) return;
    const controller = new AbortController();
    started.current = controller;
    setStarting(true);
    try {
      const result = await chatApi.startGuardianChat(grantID, controller.signal);
      await refreshChat(controller.signal);
      if (!controller.signal.aborted) {
        setContactsOpen(false);
        selectConversation(result.id);
      }
    } catch (reason) {
      if (!controller.signal.aborted) setContactsError(reason instanceof Error ? reason.message : "Не удалось открыть диалог.");
    } finally {
      started.current = null;
      if (!controller.signal.aborted) setStarting(false);
    }
  }

  function openAttachedReceipt(conversationID: string, file: ChatFile, onSent?: () => void) {
    setReceipt({conversationID, onSent, attached: {name: file.filename, async load() {
      if (file.size_bytes > 512 * 1024) throw new Error("Для чека подойдёт PNG или JPEG размером до 512 КБ.");
      const response = await fetch(chatApi.download(conversationID, file.id), {credentials: "same-origin", cache: "no-store"});
      if (!response.ok) throw new Error("Изображение больше недоступно. Прикрепите чек заново.");
      const blob = await response.blob();
      return new File([blob], file.filename, {type: blob.type});
    }}});
  }

  function openReview(assignment: string, attempt?: number) {
    if (teacher && conversation && !conversation.guardian_id) setReview({ conversation: conversation.id, assignment, attempt });
  }
  const context = conversation && <ConversationContext key={conversation.id} id={conversation.id}
    name={nameOf(conversation)} role={contactRole} timezone={timezone} teacher={teacher} initial={activeSelection?.context} initialUnavailable={activeSelection?.context_unavailable}
    family={conversation.guardian_id ? { student: conversation.student_id, isGuardian: conversation.guardian_id === accountID } : undefined}
    onReview={teacher && !conversation.guardian_id ? openReview : undefined}
    onClose={overlay ? () => setDrawerID(undefined) : undefined}
    onRemind={text => {
      setDrafts(previous => ({
        ...previous, [conversation.id]: [previous[conversation.id]?.trimEnd(), text].filter(Boolean).join("\n\n").slice(0, 4000),
      }));
      setDrawerID(undefined);
    }} />;

  return (
    <section className={`messages-layout${!overlay && contextOpen && conversation ? " with-context" : ""}${showThread ? " mobile-thread-open" : ""}`}>
      <aside className="dialog-list" hidden={showThread}>
        <div className="dialog-list-top">
          <div className="dialog-list-heading"><h1>Сообщения</h1>
            <div className="dialog-list-actions">
              {(dashboard.conversations.length > 0 || contacts.length > 0) && <button className="messenger-icon list-add" type="button" aria-label="Новый диалог" onClick={() => {setContactsOpen(true);setContactSearch("");setContactPages([]);setSearchedContacts(undefined);reloadContacts();}}><Icon name="plus" size={20}/></button>}
            </div>
          </div>
          {canSendReceipt ? <button type="button" className="chat-text-button chat-receipt-action" onClick={() => setReceipt({conversationID: conversation?.guardian_id === accountID ? conversation.id : undefined})}>Отправить чек</button> : null}
          <label className="search-field"><Icon name="search" size={18} /><input aria-label="Поиск по диалогам" placeholder="Поиск по диалогам" value={query} maxLength={120} onChange={(event) => { setCursors([]); setQuery(event.target.value); }} /></label>
          {hasGuardianChats && <div role="group" aria-label="Тип диалога" className="chat-contact-filters">
            {([["all", "Все"], ["student", "Ученики"], ["guardian", "Родители"]] as const).map(([type, label]) =>
              <button key={type} type="button" aria-pressed={filter === type} onClick={() => { setCursors([]); setFilter(type); }}>{label}</button>)}
          </div>}
        </div>
        <div className="dialog-list-scroll">
          {error ? <div className="chat-list-error" role="alert"><p className="field-error">{error}</p><button className="secondary" type="button" onClick={reload}>Обновить диалоги</button></div> : null}
          {visible.length === 0 ? <p className="empty" role="status">{query.trim() || items.length ? "По этому запросу диалогов нет." : "Диалоги появятся после подтверждения связи."}</p> : visible.map(item => (
            <button key={item.id} type="button" title={nameOf(item)} aria-pressed={item.id === conversation?.id} className={item.id === conversation?.id ? "dialog-row active" : "dialog-row"} onClick={() => selectConversation(item.id)}>
              <ContactAvatar name={nameOf(item)} />
              <span className="dialog-copy">
                <span className="dialog-copy-row"><strong>{nameOf(item)}</strong>{item.last_message_at && <time dateTime={item.last_message_at}>{dialogTime(item.last_message_at)}</time>}</span>
                {item.guardian_id && <span className="chat-child-label">{item.student_name}</span>}
                <span className="dialog-copy-row">
                  {drafts[item.id]?.trim() && <span className="draft-label">Черновик</span>}
                  <small>{drafts[item.id]?.trim() || item.last_message || "Нет сообщений"}</small>
                  {item.unread_count ? <em aria-label={`Непрочитанных сообщений: ${item.unread_count}`}>{item.unread_count > 99 ? "99+" : item.unread_count}</em> : null}
                </span>
              </span>
            </button>
          ))}
          {pageRead && (cursors.length > 0 || activePage?.next_cursor) && <div className="chat-pagination">
            {cursors.length > 0 && <button className="secondary" type="button" onClick={() => setCursors(current => current.slice(0, -1))}>Предыдущие</button>}
            {activePage?.next_cursor && <button className="secondary" type="button" onClick={() => setCursors(current => [...current, activePage.next_cursor!])}>Следующие</button>}
          </div>}
        </div>
      </aside>
      <section className="chat-panel" aria-label="Активный чат" hidden={compact && !showThread}>
        {showThread && !conversation && <button className="chat-back secondary" type="button" onClick={() => selectConversation()}>К диалогам</button>}
        {(pageRead ? Object.values(visited) : dashboard.conversations.filter(item => item.id === conversation?.id || item.id in drafts)).map(item =>
          <div key={item.id} className="conversation-thread" hidden={item.id !== conversation?.id}>
            <ConversationThread initial={pageRead ? activeSelection?.thread : undefined} onUnavailable={() => revokeVisibleConversation(item.id)} onChanged={pageRead ? reload : undefined} onReview={teacher && !item.guardian_id && item.id === conversation?.id ? openReview : undefined} active={item.id === conversation?.id} conversation={item}
              body={drafts[item.id] ?? ""} setBody={body => setDrafts(previous => ({...previous, [item.id]: body}))}
              compact={compact} onBack={() => selectConversation()} contextOpen={contextOpen} onContext={toggleContext}
              onSendAsReceipt={canSendReceipt && (!item.guardian_id || item.guardian_id === accountID) ? (file, onSent) => openAttachedReceipt(item.id, file, onSent) : undefined} />
          </div>)}
        {!conversation ? <p className="empty" role="status">{selectedID !== null ? pageRead && !activeSelection && !error ? "Загружаем диалог…" : "Диалог недоступен." : "Нет доступных диалогов."}</p> : null}
      </section>
      {!overlay && contextOpen && conversation && <aside className="student-context" aria-label="Информация о чате">{context}</aside>}
      {drawerOpen && <dialog ref={drawer} className="chat-context-drawer" aria-label="Информация о чате"
        onCancel={event => { event.preventDefault(); setDrawerID(undefined); }}
        onClick={event => { if (event.target === event.currentTarget) setDrawerID(undefined); }}>
        <div className="student-context">{context}</div>
      </dialog>}
      {review && review.conversation === conversation?.id && <HomeworkReviewDialog
        key={`${review.assignment}:${review.attempt ?? 0}`}
        assignment={review.assignment} attempt={review.attempt} close={() => setReview(undefined)}
        onChanged={reload} />}
      {contactsOpen && <dialog ref={contactsDialog} className="chat-contacts-dialog" aria-label="Новый диалог"
        onCancel={event => {event.preventDefault(); if (!starting) setContactsOpen(false);}}>
        <div className="chat-context-heading"><h2>Новый диалог</h2><button className="messenger-icon" type="button" aria-label="Закрыть контакты"
          disabled={starting} onClick={() => setContactsOpen(false)}><Icon name="close"/></button></div>
        {pageRead && <label className="search-field"><Icon name="search" size={18}/><input aria-label="Поиск семейного контакта"
          value={contactSearch} maxLength={120} onChange={event => {
            setContactSearch(event.target.value); setContactPages([]); setSearchedContacts(undefined);
          }}/></label>}
        {(contactsError || searchContactsError) && <p className="field-error" role="alert">{searchContactsError || contactsError}</p>}
        {contacts.length === 0 && <p className="muted">Для нового семейного чата требуется отдельное разрешение.</p>}
        <ul className="chat-contacts-list">
          {(pageRead ? searchedContacts?.contacts ?? [] : contacts).filter(contact => !dashboard.conversations.some(item => item.guardian_grant_id === contact.id)).map(contact => {
            const name = contact.tutor_id === accountID ? contact.guardian_name : contact.tutor_name;
            return <li key={contact.id}><button className="dialog-row" type="button" disabled={starting} onClick={() => void startGuardianChat(contact.id)}>
              <ContactAvatar name={name}/><span className="dialog-copy"><strong>{name}</strong><small>{contact.student_name}</small></span>
            </button></li>;
          })}
          {dashboard.conversations.map(item => <li key={item.id}><button className="dialog-row" type="button" disabled={starting}
            onClick={() => {setContactsOpen(false); selectConversation(item.id);}}>
            <ContactAvatar name={nameOf(item)}/><span className="dialog-copy"><strong>{nameOf(item)}</strong>{item.guardian_id && <small>{item.student_name}</small>}</span>
          </button></li>)}
        </ul>
        {pageRead && (contactPages.length > 0 || searchedContacts?.next_cursor) && <div className="chat-pagination">
          {contactPages.length > 0 && <button className="secondary" type="button" onClick={() => {
            setContactPages(current => current.slice(0, -1)); setSearchedContacts(undefined);
          }}>Предыдущие контакты</button>}
          {searchedContacts?.next_cursor && <button className="secondary" type="button" onClick={() => {
            const next = searchedContacts.next_cursor;
            if (next) setContactPages(current => [...current, next]);
            setSearchedContacts(undefined);
          }}>Следующие контакты</button>}
        </div>}
      </dialog>}
      {canSendReceipt && receipt && (!receipt.conversationID || receiptConversation) ? <FamilyReceiptDialog accountID={accountID} attached={receipt.attached}
        scope={receiptConversation && receiptConversation.guardian_id === accountID ? { studentID: receiptConversation.student_id, relationID: receiptConversation.relation_id } : undefined}
        onClose={() => setReceipt(undefined)} onSent={receipt.onSent}/> : null}
    </section>
  );
}
