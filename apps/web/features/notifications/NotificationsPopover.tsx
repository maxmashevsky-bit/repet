"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { productApi } from "../../shared/api/client";
import { formatDateTime } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { Icon } from "../ui/Icon";

export function NotificationsPopover({ unread }: { unread: number }) {
  const { dashboard, refresh } = useWorkspace();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const container = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const id = useId();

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
      await refresh();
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
          {error ? <p className="field-error" role="alert">{error}</p> : null}
          {dashboard.notifications.length === 0 ? (
            <p className="empty">Пока нет уведомлений.</p>
          ) : (
            <ul className="stack-list">
              {dashboard.notifications.map((item) => (
                <li key={item.id} className={item.read_at ? "" : "unread"}>
                  <Link href={item.href} onClick={() => { setOpen(false); if (!item.read_at) void productApi.markNotificationRead(item.id).then(refresh).catch((err: unknown) => setError(err instanceof Error ? err.message : "Не удалось обновить уведомление")); }}>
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
