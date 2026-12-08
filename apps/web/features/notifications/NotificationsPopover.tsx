"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { productApi } from "../../shared/api/client";
import { notificationChannelNames } from "../../shared/api/notification-channels";
import type { NotificationItem } from "../../shared/api/types";
import { formatDateTime } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";
import { NotificationChannelIcon } from "./NotificationChannelIcon";

export function NotificationsPopover({ unread }: { unread: number }) {
  const { dashboard, refreshNotifications } = useWorkspace();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  const [list, setList] = useState<{ key: string; items?: NotificationItem[]; error?: string }>();
  const container = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const id = useId();
  const key = `${dashboard.user.id}:${dashboard.notifications.version}:${retry}`;
  const current = list?.key === key ? list : undefined;
  const listLoaded = current !== undefined;

  useEffect(() => {
    if (!open || listLoaded) return;
    const controller = new AbortController();
    productApi.notifications(controller.signal).then(
      items => { if (!controller.signal.aborted) setList({ key, items }); },
      err => { if (!controller.signal.aborted) setList({ key, error: err instanceof Error ? err.message : "Не удалось загрузить уведомления" }); },
    );
    return () => controller.abort();
  }, [open, key, listLoaded]);

  useEffect(() => {
    if (!open) return;
    heading.current?.focus({preventScroll: true});
    function dismissOutside(event: PointerEvent) {
      if (event.target instanceof Node && !container.current?.contains(event.target)) setOpen(false);
    }
    function dismissOnEscape(event: KeyboardEvent) {
      if (event.key !== "Escape") return;
      setOpen(false);
      trigger.current?.focus({preventScroll: true});
    }
    document.addEventListener("pointerdown", dismissOutside);
    document.addEventListener("keydown", dismissOnEscape);
    return () => {
      document.removeEventListener("pointerdown", dismissOutside);
      document.removeEventListener("keydown", dismissOnEscape);
    };
  }, [open]);

  async function markAll() {
    setLoading(true);
    setError("");
    try {
      await productApi.markAllNotificationsRead();
      await refreshNotifications();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось обновить уведомления");
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="notifications" ref={container}>
      <button className="bell-button" ref={trigger} type="button" aria-label="Открыть уведомления" aria-expanded={open} aria-controls={open ? id : undefined}
        aria-describedby={unread ? `${id}-count` : undefined} onClick={() => setOpen(value => !value)}>
        <Icon name="bell" size={25} />
        {unread > 0 ? <><strong aria-hidden="true">{unread > 99 ? "99+" : unread}</strong><span className="sr-only" id={`${id}-count`}>Непрочитанных: {unread}</span></> : null}
      </button>
      {open ? (
        <section className="popover" id={id} aria-labelledby={`${id}-title`}>
          <header>
            <h2 ref={heading} id={`${id}-title`} tabIndex={-1}>Уведомления</h2>
            <button type="button" className="link-button" disabled={loading || unread === 0} onClick={markAll}>
              {loading ? "Отмечаем…" : "Отметить все"}
            </button>
          </header>
          <div className="notification-connect">
            <Link className="notification-connect-action" href="/settings#notification-channels" onClick={() => setOpen(false)}>
              Подключить уведомления <Icon name="arrow" size={18} />
            </Link>
            <div className="notification-connect-channels">
              {(["telegram", "vk"] as const).map(channel => (
                <Link key={channel} href={`/settings#${channel}`} onClick={() => setOpen(false)}>
                  <NotificationChannelIcon channel={channel} />
                  {notificationChannelNames[channel]}
                </Link>
              ))}
            </div>
          </div>
          {error ? <p className="field-error" role="alert">{error}</p> : null}
          {!current ? <p role="status" className="muted">Загружаем уведомления…</p>
          : current.error ? <div className="actions"><p role="alert">{current.error}</p><button type="button" className="secondary" onClick={() => setRetry(value => value + 1)}>Повторить</button></div>
          : !current.items?.length ? (
            <p className="empty">Пока нет уведомлений.</p>
          ) : (
            <ul className="stack-list">
              {current.items.map((item) => (
                <li key={item.id} className={item.read_at ? "" : "unread"}>
                  <Link href={item.href} onClick={() => { setOpen(false); if (!item.read_at) void productApi.markNotificationRead(item.id).then(() => refreshNotifications()).catch((err: unknown) => setError(err instanceof Error ? err.message : "Не удалось обновить уведомление")); }}>
                    <strong>{item.title}</strong>
                    <span>{item.body}</span>
                    <small>{formatDateTime(item.created_at, dashboard.user.timezone)}</small>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : null}
    </div>
  );
}
