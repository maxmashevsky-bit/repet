"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { authApi } from "../../shared/api/client";
import { formatDateTime } from "../../shared/lib/date";

export function AccountPrivacy({timezone}: {timezone: string}) {
  const [requestDate, setRequestDate] = useState<string | null | undefined>(undefined);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    authApi.deletionRequest(controller.signal).then(result => {
      if (!controller.signal.aborted) setRequestDate(result.requested_at);
    }).catch(() => {
      if (!controller.signal.aborted) setError("Не удалось загрузить состояние запроса.");
    });
    return () => controller.abort();
  }, []);

  async function requestDeletion() {
    if (busy || !window.confirm("Подать запрос на удаление аккаунта?")) return;
    setBusy(true);
    setError("");
    try {
      const result = await authApi.requestDeletion();
      setRequestDate(result.requested_at);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось подать запрос.");
    } finally {
      setBusy(false);
    }
  }

  return <section id="privacy" className="panel form-stack">
    <h2>Приватность</h2>
    <p><Link href="/privacy">Политика конфиденциальности</Link></p>
    <p><a href={authApi.profileExportPath} download>Скачать данные профиля и согласий</a></p>
    {error ? <p className="field-error" role="alert">{error}</p> : null}
    {requestDate ? <p role="status">Запрос на удаление подан {formatDateTime(requestDate, timezone)} и ожидает обработки.</p> : <div>
      <button className="secondary" type="button" disabled={busy || requestDate === undefined} onClick={() => void requestDeletion()}>Запросить удаление аккаунта</button>
    </div>}
  </section>;
}
