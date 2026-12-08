"use client";

import { useEffect, useRef, useState } from "react";
import { ApiError } from "../../shared/api/client";
import { tutorApplicationGoals, tutorApplicationsApi, type TutorApplicationPage, type TutorApplicationStatus } from "../../shared/api/tutor-applications";
import { formatDateTime } from "../../shared/lib/date";
import { useWorkspace } from "../app-shell/AppShell";
import { usePolling } from "../messages/usePolling";
import { Icon } from "../ui/Icon";
import styles from "./tutor-applications-inbox.module.css";

const statusLabels: Record<TutorApplicationStatus, string> = {
  new: "Новая",
  contacted: "Связался",
  booked: "Записан",
};

type PageQuery = { offsets: number[] };
type Result = { query: PageQuery; page?: TutorApplicationPage; error?: string; forbidden?: boolean };

export function TutorApplicationsDashboardInbox() {
  const { dashboard: { user } } = useWorkspace();
  return user.role === "tutor" && user.email_verified !== false ? <TutorApplicationsInbox key={user.id} timezone={user.timezone} /> : null;
}

function TutorApplicationsInbox({ timezone }: { timezone: string }) {
  const [query, setQuery] = useState<PageQuery>({ offsets: [0] });
  const [result, setResult] = useState<Result>();
  const [isUpdating, setIsUpdating] = useState(false);
  const [updateError, setUpdateError] = useState("");
  const updating = useRef(false);
  const requestVersion = useRef(0);
  const section = useRef<HTMLElement>(null);
  const enabled = result?.page?.enabled === true;
  const canPoll = !result?.forbidden && result?.page?.enabled !== false;

  const reload = usePolling(async (signal) => {
    if (updating.current) return;
    const version = requestVersion.current;
    const offset = query.offsets[query.offsets.length - 1];
    try {
      const page = await tutorApplicationsApi.list(offset, signal);
      if (!signal.aborted && version === requestVersion.current) setResult({ query, page });
    } catch (error) {
      if (signal.aborted || version !== requestVersion.current) return;
      if (error instanceof ApiError && error.status === 403) {
        setResult({ query, forbidden: true });
        return;
      }
      setResult((current) => ({
        query,
        page: current?.query === query ? current.page : undefined,
        error: "Не удалось загрузить заявки. Попробуйте обновить список.",
      }));
      throw error;
    }
  }, canPoll && !isUpdating, 30_000);

  useEffect(() => {
    if (enabled && window.location.hash === "#tutor-applications") section.current?.scrollIntoView({ block: "start" });
  }, [enabled]);

  function changeQuery(change: (current: PageQuery) => PageQuery) {
    requestVersion.current += 1;
    setQuery(change);
    reload();
  }

  function refresh() {
    changeQuery((current) => ({ ...current }));
  }

  async function updateStatus(id: string, status: TutorApplicationStatus) {
    if (updating.current) return;
    updating.current = true;
    requestVersion.current += 1;
    setIsUpdating(true);
    setUpdateError("");
    try {
      await tutorApplicationsApi.updateStatus(id, status);
      refresh();
    } catch {
      setUpdateError("Не удалось изменить статус заявки. Попробуйте ещё раз.");
    } finally {
      updating.current = false;
      setIsUpdating(false);
    }
  }

  if (!result || result.forbidden || result.page?.enabled === false) return null;
  const page = result.page;
  const loading = result.query !== query;
  const busy = loading || isUpdating;
  const nextOffset = page?.next_offset ?? null;
  const headingID = "tutor-applications-title";

  return (
    <section ref={section} id="tutor-applications" className={`panel ${styles.inbox}`} aria-labelledby={headingID} aria-busy={busy}>
      <header className={styles.header}>
        <div className={styles.heading}>
          <span className="soft-icon"><Icon name="task" size={22} /></span>
          <h2 id={headingID}>Заявки на занятия</h2>
          {page && <span className={styles.count} role="status">Новые · {page.new_count}</span>}
        </div>
        <button className="button secondary" type="button" disabled={busy} onClick={refresh}>
          {loading ? "Обновляем…" : "Обновить"}
        </button>
      </header>

      {result.error && !loading && <p className="field-error" role="alert">{result.error}</p>}
      {updateError && <p className="field-error" role="alert">{updateError}</p>}
      {page?.applications.length === 0 && <p className="empty">На этой странице заявок пока нет.</p>}
      {page && page.applications.length > 0 && (
        <ul className={styles.list}>
          {page.applications.map((application) => (
            <li className={styles.card} key={application.id}>
              <div className={styles.cardHeading}>
                <h3>{application.name}</h3>
                <time dateTime={application.created_at}>{formatDateTime(application.created_at, timezone)}</time>
              </div>
              <dl className={styles.details}>
                <div><dt>Контакт</dt><dd>{application.contact}</dd></div>
                <div><dt>Цель</dt><dd>{tutorApplicationGoals[application.goal] ?? application.goal}</dd></div>
                {application.grade && <div><dt>Класс или курс</dt><dd>{application.grade}</dd></div>}
                {application.note && <div><dt>Комментарий</dt><dd className={styles.note}>{application.note}</dd></div>}
              </dl>
              <label>
                Статус
                <select
                  aria-label={`Статус заявки ${application.name}`}
                  value={application.status}
                  disabled={busy}
                  onChange={(event) => void updateStatus(application.id, event.target.value as TutorApplicationStatus)}
                >
                  {Object.entries(statusLabels).map(([status, label]) => <option key={status} value={status}>{label}</option>)}
                </select>
              </label>
            </li>
          ))}
        </ul>
      )}
      {(query.offsets.length > 1 || nextOffset !== null) && (
        <div className={styles.pagination}>
          <button className="button secondary" type="button" disabled={busy || query.offsets.length === 1}
            onClick={() => changeQuery(({ offsets }) => ({ offsets: offsets.slice(0, -1) }))}>Назад</button>
          <button className="button secondary" type="button" disabled={busy || nextOffset === null}
            onClick={() => {
              if (nextOffset !== null) changeQuery(({ offsets }) => ({ offsets: [...offsets, nextOffset] }));
            }}>Дальше</button>
        </div>
      )}
    </section>
  );
}
