"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { createContext, ReactNode, useContext, useEffect, useMemo, useRef, useState } from "react";
import { authApi, productApi, ApiError } from "../../shared/api/client";
import type { Dashboard } from "../../shared/api/types";
import { clearUserDrafts } from "../../shared/lib/answer-drafts";
import { clearVerificationReturn, dashboardPath, verificationHref } from "../../shared/lib/auth-navigation";
import { usePolling } from "../messages/usePolling";
import { NotificationsPopover } from "../notifications/NotificationsPopover";
import { Brand } from "../ui/Brand";
import { Icon } from "../ui/Icon";

type WorkspaceContext = {
  dashboard: Dashboard;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
  refreshConversations: (signal?:AbortSignal)=>Promise<void>;
};

const Context = createContext<WorkspaceContext | null>(null);

const nav = [
  { href: dashboardPath, label: "Главное" },
  { href: "/messages", label: "Сообщения" },
  { href: "/calendar", label: "Календарь" },
  { href: "/tasks", label: "Задания" }
];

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
  const [error, setError] = useState("");
  const [sessionExpired, setSessionExpired] = useState(false);
  const [loadAttempt, setLoadAttempt] = useState(0);
  const [menuOpen, setMenuOpen] = useState(false);
  const drawer = useRef<HTMLDialogElement>(null);
  const pathname = usePathname();
  const router = useRouter();
  const notificationEpoch=useRef(0),conversationEpoch=useRef(0),dashboardEpoch=useRef(0);

  async function refresh() {
    const generation=++dashboardEpoch.current,notifications=++notificationEpoch.current,conversations=++conversationEpoch.current;
    setError("");
    try {
      const next=await productApi.dashboard();
      if(generation===dashboardEpoch.current)setDashboard(previous=>({...next,notifications:notifications===notificationEpoch.current||!previous?next.notifications:previous.notifications,conversations:conversations===conversationEpoch.current||!previous?next.conversations:previous.conversations}));
    } catch (err) {
      if (generation === dashboardEpoch.current) {
        setError(err instanceof Error ? err.message : "Не удалось загрузить данные");
        setSessionExpired(err instanceof ApiError && err.status === 401);
      }
    }
  }

  useEffect(() => {
    let active = true;
    async function load() {
      try {
        const next = await productApi.dashboard();
        if (active) setDashboard(next);
      } catch (err) {
        if (!active) return;
        if (err instanceof ApiError && err.code === "email_unverified") {
          try {
            const account = await productApi.me();
            if (active) router.replace(verificationHref(account.id, window.location.pathname + window.location.search + window.location.hash));
          } catch {
            if (active) setError("Не удалось проверить аккаунт. Обновите страницу.");
          }
          return;
        }
        setError(err instanceof Error ? err.message : "Не удалось загрузить данные");
        setSessionExpired(err instanceof ApiError && err.status === 401);
      }
    }
    void load();
    return () => { active = false; };
  }, [router, loadAttempt]);

  useEffect(() => {
    const desktop = window.matchMedia("(min-width: 1181px)");
    function closeOnDesktop(event: MediaQueryListEvent) {
      if (event.matches) drawer.current?.close();
    }
    desktop.addEventListener("change", closeOnDesktop);
    return () => desktop.removeEventListener("change", closeOnDesktop);
  }, []);

  usePolling(async(signal)=>{
    const generation=notificationEpoch.current;
    const notifications=await productApi.notifications(signal);
    if(!signal.aborted&&generation===notificationEpoch.current)setDashboard(old=>old?{...old,notifications}:old);
  },Boolean(dashboard),20000);

  async function refreshConversations(signal?:AbortSignal){
    const generation=++conversationEpoch.current,conversations=await productApi.conversations(signal);
    if(!signal?.aborted&&generation===conversationEpoch.current)setDashboard(old=>old?{...old,conversations}:old);
  }

  async function logout() {
    const userID = dashboard?.user.id;
    await authApi.logout();
    if (userID) {
      clearVerificationReturn(userID);
      try { clearUserDrafts(userID); } catch { /* Blocked storage must not prevent signing out. */ }
    }
    ++dashboardEpoch.current;
    setDashboard(null);
    router.replace("/login");
  }

  const unread = useMemo(() => dashboard?.notifications.filter((item) => !item.read_at).length ?? 0, [dashboard]);

  if (!dashboard && !error) {
    return <main className="full-state"><p role="status">Загружаем кабинет…</p></main>;
  }

  if (!dashboard) {
    return (
      <main className="full-state">
        <h1>Не удалось открыть кабинет</h1>
        <p role="alert">{error}</p>
        {sessionExpired ? <Link className="button" href="/login">Войти заново</Link> :
          <button type="button" onClick={() => { setError(""); setLoadAttempt(value => value + 1); }}>Повторить</button>}
      </main>
    );
  }

  return (
    <Context.Provider value={{ dashboard, logout, refresh, refreshConversations }}>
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
              {sessionExpired ? <Link className="button" href="/login">Войти заново</Link> : <button type="button" onClick={refresh}>Повторить</button>}
            </div>
          ) : null}
          {children}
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
      </div>
    </Context.Provider>
  );
}
