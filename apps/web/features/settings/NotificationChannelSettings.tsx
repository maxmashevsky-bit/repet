"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { ApiError } from "../../shared/api/client";
import { notificationChannelApi, notificationChannelNames, type NotificationChannel, type NotificationChannelSettings as ChannelSettings, type NotificationPreferences } from "../../shared/api/notification-channels";
import { formatDateTime } from "../../shared/lib/date";
import { authHref } from "../../shared/lib/auth-navigation";
import { telegramOnboardingPath, telegramOnboardingRoles, type TelegramOnboardingIntent } from "../../shared/lib/telegram-onboarding";
import { usePolling } from "../messages/usePolling";
import { NotificationChannelIcon } from "../notifications/NotificationChannelIcon";

const categories = {
  assignments: "Назначения и сроки ДЗ",
  reviews: "Сдача и результаты ДЗ",
  lessons: "Занятия"
} satisfies Record<keyof NotificationPreferences, string>;
const categoryKeys = Object.keys(categories) as (keyof NotificationPreferences)[];

function actionError(error: unknown, channel: NotificationChannel) {
  const name = notificationChannelNames[channel];
  if (error instanceof ApiError) {
    if (error.code === `${channel}_account_conflict`) {
      return `Этот аккаунт ${name} уже связан с другим аккаунтом «Репета». Отключите ${name} в настройках того аккаунта, затем повторите подключение.`;
    }
    if (error.code === `${channel}_link_expired`) {
      return "Срок действия ссылки истёк. Создайте новую ссылку.";
    }
    if (error.code === "telegram_tutor_mfa_required") {
      return "Чтобы подключить бота преподавателя, войдите с кодом из приложения-аутентификатора.";
    }
  }
  return error instanceof Error ? error.message : `Не удалось изменить настройки ${name}.`;
}

export function NotificationChannelSettings({ channel, timezone, telegramIntent }: {
  channel: NotificationChannel;
  timezone: string;
  telegramIntent?: TelegramOnboardingIntent;
}) {
  const api = notificationChannelApi[channel];
  const name = notificationChannelNames[channel];
  const isVK = channel === "vk";
  const [settings, setSettings] = useState<ChannelSettings>();
  const [startLink, setStartLink] = useState<{ id: string; href: string }>();
  const [draft, setDraft] = useState<NotificationPreferences>();
  const [loadError, setLoadError] = useState("");
  const [error, setError] = useState("");
  const [needsTutorLogin, setNeedsTutorLogin] = useState(false);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const mutation = useRef(false);
  const version = useRef(0);
  const chatLink = useRef<HTMLAnchorElement>(null);

  async function load(signal?: AbortSignal, background = false) {
    if (mutation.current) return;
    const current = ++version.current;
    try {
      const next = await api.settings(signal);
      if (signal?.aborted || current !== version.current) return;
      setSettings(next);
      setStartLink(previous => next.request?.status === "pending" && previous?.id === next.request.id ? previous : undefined);
      setLoadError("");
    } catch (reason) {
      if (signal?.aborted || current !== version.current) return;
      if (background) throw reason;
      setLoadError(reason instanceof Error ? reason.message : `Не удалось загрузить настройки ${name}.`);
    }
  }

  const connection = settings?.connection;
  const pending = settings?.request;
  const waiting = pending?.status === "pending";
  const reserved = pending?.status === "reserved";
  const start = waiting && startLink?.id === pending.id ? startLink : undefined;
  const preferences = draft ?? settings?.preferences;
  const preferencesChanged = draft && categoryKeys.some(key => draft[key] !== settings?.preferences[key]);
  const shouldRefresh = !busy && ((!settings && !loadError) || (settings?.enabled === true && waiting));
  usePolling(signal => load(signal, settings !== undefined), shouldRefresh, 4000);

  useEffect(() => {
    if (start) chatLink.current?.focus();
  }, [start]);

  async function change(operation: () => Promise<ChannelSettings>, success = "", savedPreferences = false) {
    if (mutation.current) return;
    mutation.current = true;
    ++version.current;
    setBusy(true);
    setError("");
    setNeedsTutorLogin(false);
    setMessage("");
    let refresh = false;
    try {
      const next = await operation();
      setSettings(next);
      setStartLink(previous => {
        if (next.request?.status !== "pending") return undefined;
        if (next.start_url) return { id: next.request.id, href: next.start_url };
        return previous?.id === next.request.id ? previous : undefined;
      });
      if (savedPreferences) setDraft(undefined);
      setMessage(success);
      setLoadError("");
    } catch (reason) {
      setError(actionError(reason, channel));
      setNeedsTutorLogin(reason instanceof ApiError && reason.code === "telegram_tutor_mfa_required");
      refresh = reason instanceof ApiError && (reason.status === 404 || reason.status === 409);
    } finally {
      mutation.current = false;
      setBusy(false);
      if (refresh) void load();
    }
  }

  return <section id={channel} tabIndex={-1} className="panel form-stack notification-settings-card" aria-labelledby={`${channel}-heading`} aria-busy={busy}>
    <h3 id={`${channel}-heading`}><NotificationChannelIcon channel={channel} />{name}</h3>
    {telegramIntent ? <p><strong>Подключение · {telegramOnboardingRoles[telegramIntent]}</strong></p> : null}
    {!settings && !loadError ? <p className="muted" role="status">Загружаем настройки…</p> : null}
    {loadError ? <div className="actions"><p className="field-error" role="alert">{loadError}</p><button type="button" className="secondary" disabled={busy} onClick={() => void load()}>Повторить</button></div> : null}
    {settings?.enabled === false ? <p className="muted">{connection ? `Связь с ${name} сохранена. Отправка пока недоступна.` : "Подключение пока недоступно."}</p> : null}
    {settings?.enabled ? <>
      <p role="status" className={connection?.available ? "status-ok" : "muted"}>
        {connection ? connection.available ? `${name} подключён` : `Уведомления недоступны. Разрешите сообщения от бота и подключите ${name} заново.` : `${name} не подключён`}
      </p>
      {connection?.available && telegramIntent ? <p>
        Вернитесь в личный чат с ботом и нажмите «Открыть меню» или отправьте <code>/menu</code>.
        {telegramIntent === "tutor" ? " Если бот просит заново подтвердить доступ преподавателя, отключите Telegram здесь и подключите его снова." : null}
      </p> : null}
      {pending?.status === "expired" ? <p className="field-error">Срок действия ссылки истёк. Создайте новую ссылку.</p> : null}
      {waiting && pending ? <>
        {start ? <>
          <p>{isVK
            ? "В чате ВК нажмите «Начать» или отправьте слово «Начать», если уже писали боту. Затем вернитесь сюда. Ссылка действует до"
            : "Нажмите «Старт» в личном чате с ботом и вернитесь сюда. Ссылка действует до"} {formatDateTime(pending.expires_at, timezone)}.</p>
          <a ref={chatLink} className="button" href={start.href} target="_blank" rel="noopener noreferrer">Открыть {name}</a>
        </> : <p>Завершите подключение в чате. Если ссылка потерялась, создайте новую.</p>}
      </> : null}
      {reserved && pending ? <p>Подключить {name} <strong dir="auto">{pending.display_name || "без отображаемого имени"}</strong>?</p> : null}
    </> : null}
    {settings && (settings.enabled || connection || waiting || reserved) ? <div className="actions">
      {settings.enabled && !connection?.available && !reserved && !start ? <button type="button" disabled={busy} onClick={() => void change(api.start)}>
        {waiting || pending?.status === "expired" ? "Создать новую ссылку" : connection ? "Подключить заново" : `Подключить ${name}`}
      </button> : null}
      {pending && (waiting || reserved) ? <>
        {settings.enabled && (reserved ? <button type="button" disabled={busy} onClick={() => void change(() => api.confirm(pending.id))}>Подтвердить подключение</button>
          : <button type="button" className="secondary" disabled={busy} onClick={() => void load()}>Обновить статус</button>)}
        <button type="button" className="secondary" disabled={busy} onClick={() => void change(() => api.cancel(pending.id), "Подключение отменено.")}>Отменить подключение</button>
      </> : null}
      {connection ? <button type="button" className="secondary" disabled={busy} onClick={() => void change(api.disconnect)}>Отключить {name}</button> : null}
    </div> : null}
    {settings?.enabled && preferences ?
      <form className="form-stack" onSubmit={event => {
        event.preventDefault();
        if (preferencesChanged) void change(() => api.savePreferences(preferences), "Настройки уведомлений сохранены.", true);
      }}>
        <fieldset className="notification-channel-preferences" disabled={busy}>
          <legend>Уведомления в {name}</legend>
          {categoryKeys.map(key => <label className="check-row" key={key}>
            <input type="checkbox" checked={preferences[key]} onChange={event => setDraft({ ...preferences, [key]: event.target.checked })} />
            {categories[key]}
          </label>)}
        </fieldset>
        <button type="submit" className="secondary" disabled={busy || !preferencesChanged}>Сохранить уведомления</button>
      </form> : null}
    {error ? <p className="field-error" role="alert">{error}</p> : null}
    {needsTutorLogin ? <Link href={authHref("/login", telegramOnboardingPath("tutor"))}>Войти с двухфакторной защитой</Link> : null}
    {message ? <p className="status-ok" role="status">{message}</p> : null}
  </section>;
}
