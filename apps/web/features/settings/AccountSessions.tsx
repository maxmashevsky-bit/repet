"use client";

import { useEffect, useState } from "react";
import { authApi, type AccountSession } from "../../shared/api/client";
import type { CatalogPage } from "../../shared/api/catalog";
import { formatDateTime } from "../../shared/lib/date";
import { ReviewPager } from "../learning-reviews/ReviewUI";

export function AccountSessions({timezone}: {timezone: string}) {
  const [offset, setOffset] = useState(0);
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState("");
  const [message, setMessage] = useState("");
  const [data, setData] = useState<{key: string; page?: CatalogPage<AccountSession>; error?: string}>();
  const key = `${offset}:${revision}`;

  useEffect(() => {
    const controller = new AbortController();
    authApi.sessions(offset, controller.signal).then(page => {
      if (!controller.signal.aborted) setData({key, page});
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setData({key, error: error instanceof Error ? error.message : "Не удалось загрузить сеансы."});
    });
    return () => controller.abort();
  }, [key, offset]);

  async function revoke(sessionID?: string) {
    if (busy || !window.confirm(sessionID ? "Завершить этот сеанс?" : "Завершить все остальные сеансы?")) return;
    setBusy(true);
    setMessage("");
    setActionError("");
    try {
      if (sessionID) await authApi.revokeSession(sessionID);
      else await authApi.revokeOtherSessions();
      setOffset(0);
      setRevision(current => current + 1);
      setMessage(sessionID ? "Сеанс завершён." : "Остальные сеансы завершены.");
    } catch (error) {
      setActionError(error instanceof Error ? error.message : "Не удалось завершить сеанс.");
    } finally {
      setBusy(false);
    }
  }

  const current = data?.key === key ? data : undefined;
  return <section id="security" className="panel form-stack">
    <h2>Активные сеансы</h2>
    {message ? <p role="status">{message}</p> : null}
    {actionError ? <p className="field-error" role="alert">{actionError}</p> : null}
    {!current ? <p role="status">Загружаем сеансы…</p> : null}
    {current?.error ? <div><p className="field-error" role="alert">{current.error}</p>
      <button type="button" className="secondary" onClick={() => setRevision(value => value + 1)}>Повторить</button></div> : null}
    {current?.page ? <>
      {current.page.total > 1 ? <div><button type="button" className="secondary" disabled={busy} onClick={() => void revoke()}>Завершить остальные сеансы</button></div> : null}
      <div className="family-rows">{current.page.items.map(session => <article key={session.id}>
        <div><h3>{session.current ? "Текущий сеанс" : "Другой сеанс"}</h3><p>Вход {formatDateTime(session.created_at, timezone)}</p>
          <p>Истекает {formatDateTime(session.expires_at, timezone)}</p></div>
        {session.current ? null : <button type="button" className="secondary" disabled={busy} onClick={() => void revoke(session.id)}>Завершить сеанс</button>}
      </article>)}</div>
      <ReviewPager page={current.page} label="Страницы активных сеансов" change={setOffset}/>
    </> : null}
  </section>;
}
