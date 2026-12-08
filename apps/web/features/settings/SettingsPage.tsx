"use client";

import { FormEvent, useEffect, useState } from "react";
import Link from "next/link";
import { productApi } from "../../shared/api/client";
import { mfaSetupHref } from "../../shared/lib/auth-navigation";
import type { TelegramOnboardingIntent } from "../../shared/lib/telegram-onboarding";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";
import {TeachingSettings} from "./TeachingSettings";
import { AccountSessions } from "./AccountSessions";
import { AccountPrivacy } from "./AccountPrivacy";
import { NotificationChannelSettings } from "./NotificationChannelSettings";
import { TelegramOnboardingSettings } from "./TelegramOnboardingSettings";

const notificationSections = new Set(["#notification-channels", "#telegram", "#vk"]);

export function SettingsPage({ telegramIntent }: { telegramIntent?: TelegramOnboardingIntent }) {
  const { dashboard, logout, refresh } = useWorkspace();
  const [displayName, setDisplayName] = useState(dashboard.user.display_name);
  const [timezone, setTimezone] = useState(dashboard.user.timezone);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    const channel = new URLSearchParams(window.location.search).get("channel");
    const hash = window.location.hash || (channel === "telegram" || channel === "vk" ? `#${channel}` : "");
    if (!notificationSections.has(hash)) return;
    const section = document.getElementById(hash.slice(1));
    section?.focus({ preventScroll: true });
    section?.scrollIntoView({ block: "start" });
  }, []);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    try {
      await productApi.updateProfile({ displayName, timezone, locale: dashboard.user.locale });
      await refresh();
      setMessage("Изменения сохранены");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось сохранить профиль");
    }
  }

  return (
    <section className="settings-layout">
      <div className="page-title full"><h1>Личный кабинет</h1><p>Профиль и настройки.</p></div>
      <aside className="panel settings-nav" aria-label="Разделы настроек">
        <Link className="active" href="#profile"><Icon name="user" />Профиль</Link>
        <Link href="#security"><Icon name="lock" />Безопасность</Link>
        <Link href="#privacy"><Icon name="shield" />Приватность</Link>
        <Link href="#notification-channels"><Icon name="bell" />Уведомления</Link>
        <Link href="/family"><Icon name="user"/>Семья</Link>
        {dashboard.user.role==="tutor"?<Link href="#teaching"><Icon name="book"/>Преподавание</Link>:null}
        <button type="button" className="danger-link" onClick={logout}>Выйти</button>
      </aside>
      <form id="profile" className="panel form-stack" onSubmit={save}>
        <h2>Профиль</h2>
        <div className="profile-editor"><span className="avatar profile-avatar">{dashboard.user.display_name.slice(0, 1)}</span><span><strong>{dashboard.user.display_name}</strong><small>{dashboard.user.role === "tutor" ? "Преподаватель" : "Ученик"}</small></span></div>
        <label>Имя<input value={displayName} onChange={(event) => setDisplayName(event.target.value)} required /></label>
        <label>Электронная почта<input value={dashboard.user.email} disabled /></label>
        <label>Часовой пояс<input value={timezone} onChange={(event) => setTimezone(event.target.value)} required /></label>
        <button type="submit">Сохранить изменения</button>
        {error ? <p className="field-error">{error}</p> : null}
        {message ? <p className="status-ok">{message}</p> : null}
      </form>
      <AccountSessions timezone={dashboard.user.timezone}/>
      {dashboard.user.mfa_available || dashboard.user.mfa_enabled ? <section className="panel form-stack">
        <h2>Двухфакторная аутентификация</h2>
        {dashboard.user.mfa_enabled ? <p>Двухфакторная аутентификация включена.</p> :
          <Link href={mfaSetupHref("/settings#security")} className="button secondary">Настроить защиту входа</Link>}
      </section> : null}
      {dashboard.user.role==="tutor"?<TeachingSettings/>:null}
      <AccountPrivacy timezone={dashboard.user.timezone}/>
      <section id="notification-channels" tabIndex={-1} className="notification-settings" aria-labelledby="notification-channels-heading">
        <h2 id="notification-channels-heading">Каналы уведомлений</h2>
        <div className="notification-settings-grid" key={dashboard.user.id}>
          {telegramIntent ? <TelegramOnboardingSettings key={telegramIntent} intent={telegramIntent} user={dashboard.user} />
            : <NotificationChannelSettings channel="telegram" timezone={dashboard.user.timezone} />}
          <NotificationChannelSettings channel="vk" timezone={dashboard.user.timezone} />
        </div>
      </section>
    </section>
  );
}
