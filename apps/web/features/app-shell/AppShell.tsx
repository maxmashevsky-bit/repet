"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, ReactNode, useCallback, useContext, useEffect, useRef, useState } from "react";
import { authApi, productApi, ApiError } from "../../shared/api/client";
import type { ConversationMessages, Dashboard, NotificationSummary, WorkspaceSection } from "../../shared/api/types";
import { ANSWER_DRAFT_ACCOUNT_KEY, answerDraftAccount, setAnswerDraftAccount } from "../../shared/lib/answer-drafts";
import { authHref, clearVerificationReturn, dashboardPath, mfaSetupHref, verificationHref } from "../../shared/lib/auth-navigation";
import { usePolling } from "../messages/usePolling";
import { NotificationsPopover } from "../notifications/NotificationsPopover";
import { Brand } from "../ui/Brand";
import { Icon, type IconName } from "../ui/Icon";

type WorkspaceContext = {
  dashboard: Dashboard;
  logout: () => Promise<void>;
  refresh: (...requested: WorkspaceSection[]) => Promise<void>;
  refreshChat: (signal?: AbortSignal, thread?: { id: string; after?: number }) => Promise<ConversationMessages | undefined>;
  refreshNotifications: (signal?: AbortSignal) => Promise<void>;
};

const Context = createContext<WorkspaceContext | null>(null);

function sameNotificationSummary(first: NotificationSummary, second: NotificationSummary) {
  return first.version === second.version && first.unread === second.unread;
}

const nav: { href: string; label: string; icon: IconName }[] = [
  { href: dashboardPath, label: "Главное", icon: "home" },
  { href: "/messages", label: "Сообщения", icon: "chat" },
  { href: "/calendar", label: "Календарь", icon: "calendar" },
  { href: "/tasks", label: "Задания", icon: "task" }
];

const overviewSections: WorkspaceSection[] = ["notifications", "relations", "conversations", "lessons", "assignment_summary"];
const rosterSections: WorkspaceSection[] = ["notifications", "relations", "conversations"];
const taskSections: WorkspaceSection[] = ["notifications", "relations", "conversations", "lessons"];
const appointmentSections: WorkspaceSection[] = ["notifications", "lessons"];
const conversationSections: WorkspaceSection[] = ["notifications", "conversations"];
const familySections: WorkspaceSection[] = ["notifications", "relations"];
const notificationSections: WorkspaceSection[] = ["notifications"];

function sectionsForRoute(pathname: string): WorkspaceSection[] {
  if (pathname === dashboardPath) return overviewSections;
  if (pathname === "/messages") return conversationSections;
  if (pathname === "/tasks") return taskSections;
  if (pathname === "/family") return familySections;
  if (pathname === "/calendar" || pathname === "/calendar/planner" ||
      /^\/tasks\/library\/(?:html|bank\/collections)\/[^/]+$/.test(pathname) && pathname !== "/tasks/library/html/import") return rosterSections;
  if (/^\/tasks\/(?!library$|progress$|review$|study$)[^/]+$/.test(pathname)) return appointmentSections;
  return notificationSections;
}

function currentSection(pathname: string, href: string) {
  return pathname === href ? "page" : pathname.startsWith(href + "/") ? "location" : undefined;
}

export function useWorkspace() {
  const value = useContext(Context);
  if (!value) throw new Error("useWorkspace must be used inside AppShell");
  return value;
}

export function AppShell({ children }: { children: ReactNode }) {
  const [dashboard, setDashboard] = useState<Dashboard | null>(null);
  const [loaded, setLoaded] = useState<ReadonlySet<WorkspaceSection>>(() => new Set());
  const [error, setError] = useState("");
  const [reloginHref, setReloginHref] = useState<string>();
  const [loadAttempt, setLoadAttempt] = useState(0);
  const [menuOpen, setMenuOpen] = useState(false);
  const drawer = useRef<HTMLDialogElement>(null);
  const pathname = usePathname();
  const router = useRouter();
  const sections = sectionsForRoute(pathname);
  const ready = sections.every(section => loaded.has(section));
  const requestVersion = useRef(0);
  const workspaceUser = useRef<string | undefined>(undefined);
  const rosterVersion = useRef<{ userID: string; version: string } | undefined>(undefined);
  const chatListVersion = useRef("");
  const versions = useRef<Record<WorkspaceSection, number>>({
    notifications: 0, conversations: 0, relations: 0, lessons: 0, assignments: 0, assignment_summary: 0
  });
  const rosterOwnerID = ready && pathname === dashboardPath && dashboard?.user.role === "tutor" ? dashboard.user.id : undefined;
  const userID = dashboard?.user.id;

  const expireWorkspace = useCallback((error: ApiError, draftAccountAtRequest: string | null) => {
    if (answerDraftAccount() === draftAccountAtRequest) setAnswerDraftAccount(null);
    ++requestVersion.current;
    workspaceUser.current = undefined;
    rosterVersion.current = undefined;
    chatListVersion.current = "";
    setLoaded(new Set());
    setDashboard(null);
    setError(error.message);
    setReloginHref(authHref("/login", window.location.pathname + window.location.search + window.location.hash));
  }, []);

  const loadWorkspace = useCallback(async (requested: WorkspaceSection[], signal?: AbortSignal) => {
    const generation = ++requestVersion.current;
    const draftAccountAtLoad = answerDraftAccount();
    for (const section of requested) versions.current[section]++;
    const snapshot = { ...versions.current };
    const isCurrent = () => !signal?.aborted && generation === requestVersion.current;
    try {
      const next = await productApi.dashboard(requested, signal, requested === conversationSections);
      if (!isCurrent()) return;
      const draftAccount = answerDraftAccount();
      if (draftAccount !== draftAccountAtLoad && draftAccount !== next.user.id) return;
      setAnswerDraftAccount(next.user.id);
      const updated = new Set(requested.filter(section => snapshot[section] === versions.current[section]));
      const isSameUser = workspaceUser.current === next.user.id;
      if (!isSameUser || updated.has("relations") || updated.has("conversations")) rosterVersion.current = undefined;
      if (!isSameUser || updated.has("conversations")) chatListVersion.current = next.conversation_list_version ?? "";
      workspaceUser.current = next.user.id;
      setDashboard(previous => {
        if (!previous || previous.user.id !== next.user.id) return next;
        return {
          user: next.user,
          relations: updated.has("relations") ? next.relations : previous.relations,
          lessons: updated.has("lessons") ? next.lessons : previous.lessons,
          assignments: updated.has("assignments") ? next.assignments : previous.assignments,
          assignment_summary: updated.has("assignment_summary") ? next.assignment_summary : previous.assignment_summary,
          conversations: updated.has("conversations") ? next.conversations : previous.conversations,
          notifications: updated.has("notifications") ? next.notifications : previous.notifications,
        };
      });
      setLoaded(previous => new Set(isSameUser ? [...previous, ...requested] : requested));
      setError("");
      setReloginHref(undefined);
    } catch (err) {
      if (!isCurrent()) return;
      if (err instanceof ApiError && err.code === "mfa_setup_required") {
        router.replace(mfaSetupHref(window.location.pathname + window.location.search + window.location.hash));
        return;
      }
      if (err instanceof ApiError && err.code === "email_unverified") {
        try {
          const account = await productApi.me();
          if (isCurrent()) router.replace(verificationHref(account.id, window.location.pathname + window.location.search + window.location.hash));
        } catch {
          if (isCurrent()) setError("Не удалось проверить аккаунт. Обновите страницу.");
        }
        return;
      }
      if (err instanceof ApiError && err.status === 401) {
        expireWorkspace(err, draftAccountAtLoad);
        return;
      }
      setError(err instanceof Error ? err.message : "Не удалось загрузить данные");
      setReloginHref(undefined);
    }
  }, [expireWorkspace, router]);

  useEffect(() => {
    const controller = new AbortController();
    void loadWorkspace(sections, controller.signal);
    return () => controller.abort();
  }, [loadAttempt, loadWorkspace, sections]);

  useEffect(() => {
    function accountChanged(event: StorageEvent) {
      if (event.key === ANSWER_DRAFT_ACCOUNT_KEY && event.newValue !== workspaceUser.current) window.location.reload();
    }
    function pageRestored(event: PageTransitionEvent) {
      if (event.persisted && workspaceUser.current && workspaceUser.current !== answerDraftAccount()) window.location.reload();
    }
    window.addEventListener("storage", accountChanged);
    window.addEventListener("pageshow", pageRestored);
    return () => {
      window.removeEventListener("storage", accountChanged);
      window.removeEventListener("pageshow", pageRestored);
    };
  }, []);

  async function refresh(...requested: WorkspaceSection[]) {
    setError("");
    await loadWorkspace(requested.length ? requested : sections);
  }

  useEffect(() => {
    const desktop = window.matchMedia("(min-width: 961px)");
    function closeOnDesktop(event: MediaQueryListEvent) {
      if (event.matches) drawer.current?.close();
    }
    desktop.addEventListener("change", closeOnDesktop);
    return () => desktop.removeEventListener("change", closeOnDesktop);
  }, []);

  async function requestInWorkspace<T>(request: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    const accountAtRequest = workspaceUser.current;
    const draftAccountAtRequest = answerDraftAccount();
    const generation = requestVersion.current;
    try {
      return await request();
    } catch (error) {
      if (error instanceof ApiError && error.status === 401 && !signal?.aborted &&
          accountAtRequest && workspaceUser.current === accountAtRequest && generation === requestVersion.current) {
        expireWorkspace(error, draftAccountAtRequest);
      }
      throw error;
    }
  }

  async function refreshNotifications(signal?: AbortSignal) {
    const generation = ++versions.current.notifications;
    const next = await requestInWorkspace(() => productApi.workspaceUpdates(undefined, signal), signal);
    if (!signal?.aborted && generation === versions.current.notifications) {
      setDashboard(previous => previous?.user.id === next.user.id && !sameNotificationSummary(previous.notifications, next.notification_summary)
        ? { ...previous, notifications: next.notification_summary } : previous);
    }
  }

  usePolling(async (signal) => {
    if (!userID) return;
    const notificationGeneration = ++versions.current.notifications;
    const checkRoster = rosterOwnerID === userID;
    const relationGeneration = checkRoster ? ++versions.current.relations : 0;
    const conversationGeneration = checkRoster ? ++versions.current.conversations : 0;
    const knownRoster = rosterVersion.current?.userID === userID ? rosterVersion.current.version : "";
    const next = await requestInWorkspace(() => productApi.workspaceUpdates(checkRoster ? knownRoster : undefined, signal), signal);
    if (signal.aborted || next.user.id !== userID || workspaceUser.current !== userID) return;
    const roster = checkRoster && relationGeneration === versions.current.relations &&
      conversationGeneration === versions.current.conversations && next.roster_version !== undefined &&
      next.relations !== undefined && next.conversations !== undefined
      ? { version: next.roster_version, relations: next.relations, conversations: next.conversations }
      : undefined;
    if (roster) {
      rosterVersion.current = { userID, version: roster.version };
      chatListVersion.current = "";
    }
    setDashboard(previous => {
      if (!previous || previous.user.id !== userID) return previous;
      const notificationsChanged = notificationGeneration === versions.current.notifications &&
        !sameNotificationSummary(previous.notifications, next.notification_summary);
      const currentRoster = relationGeneration === versions.current.relations &&
        conversationGeneration === versions.current.conversations ? roster : undefined;
      if (!currentRoster && !notificationsChanged) return previous;
      return {
        ...previous,
        notifications: notificationsChanged ? next.notification_summary : previous.notifications,
        relations: currentRoster?.relations ?? previous.relations,
        conversations: currentRoster?.conversations ?? previous.conversations,
      };
    });
  }, Boolean(userID) && (pathname !== "/messages" || !ready), 20_000, undefined, false);

  async function refreshChat(signal?: AbortSignal, thread?: { id: string; after?: number }) {
    const conversationGeneration = ++versions.current.conversations;
    const notificationGeneration = ++versions.current.notifications;
    const next = await requestInWorkspace(() => productApi.chatUpdates(chatListVersion.current, signal, thread), signal);
    if (signal?.aborted || workspaceUser.current !== userID) return;
    const conversations = conversationGeneration === versions.current.conversations ? next.conversations : undefined;
    const notifications = notificationGeneration === versions.current.notifications ? next.notification_summary : undefined;
    if (conversations !== undefined) {
      chatListVersion.current = next.list_version;
      rosterVersion.current = undefined;
    }
    setDashboard(previous => {
      if (!previous || previous.user.id !== userID) return previous;
      const notificationsChanged = notifications && !sameNotificationSummary(previous.notifications, notifications);
      if (!conversations && !notificationsChanged) return previous;
      return {
        ...previous,
        conversations: conversations ?? previous.conversations,
        notifications: notificationsChanged ? notifications : previous.notifications,
      };
    });
    return next.thread;
  }

  async function logout() {
    const userID = dashboard?.user.id;
    await authApi.logout();
    if (userID) clearVerificationReturn(userID);
    ++requestVersion.current;
    for (const section of overviewSections) versions.current[section]++;
    workspaceUser.current = undefined;
    rosterVersion.current = undefined;
    chatListVersion.current = "";
    setLoaded(new Set());
    setDashboard(null);
    router.replace("/login");
  }

  const unread = dashboard?.notifications.unread ?? 0;

  if (!dashboard && !error) {
    return <main className="full-state"><p role="status">Загружаем кабинет…</p></main>;
  }

  if (!dashboard) {
    return (
      <main className="full-state">
        <h1>Не удалось открыть кабинет</h1>
        <p role="alert">{error}</p>
        {reloginHref ? <Link className="button" href={reloginHref}>Войти заново</Link> :
          <button type="button" onClick={() => { setError(""); setLoadAttempt(value => value + 1); }}>Повторить</button>}
      </main>
    );
  }

  return (
    <Context.Provider value={{ dashboard, logout, refresh, refreshChat, refreshNotifications }}>
      <div className="app-frame">
        <a className="skip-link" href="#content">Перейти к содержимому</a>
        <header className="app-header">
          <Brand href={dashboardPath} />
          <nav className="top-nav" aria-label="Главное меню">
            {nav.map((item) => (
              <Link key={item.href} href={item.href} aria-current={currentSection(pathname, item.href)} className={currentSection(pathname, item.href) ? "active" : ""}>
                {item.label}
              </Link>
            ))}
          </nav>
          <div className="header-actions">
            <NotificationsPopover unread={unread} />
            <Link href="/settings" className="profile-link" title={dashboard.user.display_name} aria-label={`Профиль: ${dashboard.user.display_name}`} aria-current={currentSection(pathname, "/settings")}>
              <span className="avatar" aria-hidden="true">{dashboard.user.display_name.slice(0, 1)}</span>
              <span className="profile-copy">
                <strong>{dashboard.user.display_name}</strong>
                <small>{dashboard.user.role === "tutor" ? "Преподаватель" : dashboard.user.role === "admin" ? "Администратор" : "Личный кабинет"}</small>
              </span>
              <Icon name="chevron" size={17} />
            </Link>
            <button className="icon-button mobile-only" type="button" aria-label="Открыть меню" aria-haspopup="dialog" aria-controls="workspace-mobile-menu" aria-expanded={menuOpen} onClick={event => {
              event.currentTarget.focus({ preventScroll: true });
              drawer.current?.showModal();
              setMenuOpen(true);
            }}>
              <Icon name="menu" />
            </button>
          </div>
        </header>

        <dialog id="workspace-mobile-menu" className="drawer" ref={drawer} aria-label="Мобильное меню" onClose={() => setMenuOpen(false)}
          onClick={event => {
            if (event.target !== event.currentTarget) return;
            const bounds = event.currentTarget.getBoundingClientRect();
            if (event.clientX < bounds.left || event.clientX > bounds.right) event.currentTarget.close();
          }}>
          <button className="icon-button drawer-close" type="button" aria-label="Закрыть меню" onClick={() => drawer.current?.close()}><Icon name="close" /></button>
          <nav aria-label="Главное меню">
            {nav.map(item => <Link key={item.href} href={item.href} aria-current={currentSection(pathname, item.href)} onClick={() => drawer.current?.close()}>
              {item.label}
            </Link>)}
            <Link href="/settings" aria-current={currentSection(pathname, "/settings")} onClick={() => drawer.current?.close()}>Настройки</Link>
          </nav>
          <button type="button" className="secondary" onClick={() => {
            void logout().catch(() => {
              drawer.current?.close();
              setError("Не удалось выйти. Повторите попытку в настройках.");
            });
          }}>Выйти</button>
        </dialog>

        <main id="content" className="content-shell" tabIndex={-1}>
          {error ? (
            <div className="notice error" role="alert">
              {error}
              {reloginHref ? <Link className="button" href={reloginHref}>Войти заново</Link> : <button type="button" onClick={() => { void refresh(); }}>Повторить</button>}
            </div>
          ) : null}
          {ready ? children : !error && <p role="status">Загружаем раздел…</p>}
        </main>
        <footer className="app-footer">
          <p>Репет</p>
          {process.env.NEXT_PUBLIC_SUPPORT_CREATOR_URL ? (
            <a className="support-link" href={process.env.NEXT_PUBLIC_SUPPORT_CREATOR_URL}>Поддержать создателя ♥</a>
          ) : null}
          <nav aria-label="Ссылки в подвале">
            <Link href="/privacy">Конфиденциальность</Link>
            <Link href="/terms">Условия использования</Link>
            <span>© {new Date().getFullYear()} Репет</span>
          </nav>
        </footer>
        <nav className="bottom-nav" aria-label="Быстрая навигация">
          {nav.map(item => <Link key={item.href} href={item.href} aria-current={currentSection(pathname, item.href)}>
            <Icon name={item.icon} size={19} />{item.label}
          </Link>)}
        </nav>
      </div>
    </Context.Provider>
  );
}
