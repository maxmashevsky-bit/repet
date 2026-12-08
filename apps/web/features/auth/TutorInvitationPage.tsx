"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { ApiError, authApi, productApi } from "../../shared/api/client";
import type { User } from "../../shared/api/types";
import { afterAuthentication, authHref, dashboardPath, tutorInvitationPath, verificationHref } from "../../shared/lib/auth-navigation";
import { Brand } from "../ui/Brand";

const storageKey = "repet:pending-tutor-invitation";
const lifetime = 60 * 60 * 1000;
const tokenPattern = /^[A-Za-z0-9_-]{43}$/;

type View = { state: "loading" | "missing" | "guest" | "unavailable" } | { state: "ready"; account: User };

function pendingToken(): string {
  try {
    const raw = window.localStorage.getItem(storageKey);
    if (raw) {
      const { token, expiresAt } = JSON.parse(raw);
      const now = Date.now();
      if (typeof token === "string" && tokenPattern.test(token) && typeof expiresAt === "number" && expiresAt > now && expiresAt <= now + lifetime) return token;
      window.localStorage.removeItem(storageKey);
    }
  } catch { /* A blocked or unreadable store is equivalent to a missing invitation. */ }
  return "";
}

export function TutorInvitationPage() {
  const router = useRouter();
  const [view, setView] = useState<View>({ state: "loading" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const token = useRef<string | null>(null);

  useEffect(() => {
    if (window.location.hash) {
      const linkToken = new URLSearchParams(window.location.hash.slice(1)).get("token") ?? "";
      token.current = tokenPattern.test(linkToken) ? linkToken : "";
      history.replaceState(history.state, "", tutorInvitationPath);
      if (token.current) {
        try {
          window.localStorage.setItem(storageKey, JSON.stringify({ token: token.current, expiresAt: Date.now() + lifetime }));
        } catch { /* A verified user can still accept the open link without local storage. */ }
      }
    }
    token.current ??= pendingToken();
    let active = true;
    const account = token.current ? productApi.me() : Promise.resolve(null);
    account.then(user => {
      if (!active) return;
      if (!user) setView({ state: "missing" });
      else if (!user.email_verified) router.replace(verificationHref(user.id, tutorInvitationPath));
      else setView({ state: "ready", account: user });
    }).catch(err => {
      if (!active) return;
      setView({ state: err instanceof ApiError && err.status === 401 ? "guest" : "unavailable" });
    });
    return () => { active = false; };
  }, [router]);

  async function accept() {
    if (view.state !== "ready" || !token.current || busy) return;
    const submittedToken = token.current;
    setBusy(true);
    setError("");
    try {
      const result = await authApi.acceptTutorInvitation(submittedToken);
      try {
        if (pendingToken() === submittedToken) window.localStorage.removeItem(storageKey);
      } catch { /* Redeeming the invitation succeeds even when browser storage is blocked. */ }
      router.replace(afterAuthentication(result.user, dashboardPath));
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        router.replace(authHref("/login", tutorInvitationPath));
        return;
      }
      if (err instanceof ApiError && err.code === "email_unverified") {
        router.replace(verificationHref(view.account.id, tutorInvitationPath));
        return;
      }
      setError(err instanceof ApiError && err.status < 500
        ? "Проверьте, что вы вошли с приглашённым адресом и ссылка ещё действует."
        : "Не удалось принять приглашение. Попробуйте ещё раз.");
      setBusy(false);
    }
  }

  return (
    <main className="legal-page">
      <Brand />
      <h1>Приглашение для преподавателя</h1>
      {view.state === "loading" ? <p role="status">Проверяем аккаунт…</p> : null}
      {view.state === "missing" ? <p>Откройте исходную ссылку из приглашения.</p> : null}
      {view.state === "unavailable" ? <p role="alert">Не удалось проверить аккаунт. Обновите страницу.</p> : null}
      {view.state === "guest" ? <>
        <p>Создайте аккаунт или войдите с адресом, на который получили приглашение.</p>
        <div className="actions">
          <Link className="button" href={authHref("/register", tutorInvitationPath)}>Регистрация</Link>
          <Link className="button secondary" href={authHref("/login", tutorInvitationPath)}>Войти</Link>
        </div>
      </> : null}
      {view.state === "ready" ? <>
        <p>Вы вошли как <strong>{view.account.email}</strong>. Примите приглашение, чтобы открыть кабинет преподавателя.</p>
        <div className="actions">
          <button type="button" disabled={busy} onClick={accept}>{busy ? "Подтверждаем…" : "Принять приглашение"}</button>
          <Link className="button secondary" href={authHref("/login", tutorInvitationPath)}>Войти в другой аккаунт</Link>
        </div>
      </> : null}
      {error ? <p className="field-error" role="alert">{error}</p> : null}
    </main>
  );
}
