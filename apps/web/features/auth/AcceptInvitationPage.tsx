"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { ApiError, productApi } from "../../shared/api/client";
import { authHref, dashboardPath, verificationHref } from "../../shared/lib/auth-navigation";

export function AcceptInvitationPage({ token }: { token: string }) {
  const router = useRouter();
  const returnTo = `/invite/${encodeURIComponent(token)}`;
  const [state, setState] = useState<"loading" | "guest" | "student" | "tutor" | "error">("loading");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let active = true;
    productApi.me().then((user) => {
      if (!active) return;
      if (user.role === "student" && user.email_verification_required && !user.email_verified) {
        router.replace(verificationHref(user.id, returnTo));
        return;
      }
      setState(user.role === "student" ? "student" : "tutor");
    }).catch(err => {
      if (!active) return;
      if (err instanceof ApiError && err.status === 401) setState("guest");
      else {
        setState("error");
        setError("Не удалось проверить аккаунт. Обновите страницу.");
      }
    });
    return () => { active = false; };
  }, [router, returnTo]);

  async function accept() {
    setBusy(true);
    setError("");
    try {
      await productApi.acceptInvitation(token);
      router.replace(dashboardPath);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось принять приглашение");
      setBusy(false);
    }
  }

  return (
    <main className="legal-page">
      <Link href="/">Репет</Link>
      <h1>Приглашение на занятия</h1>
      {state === "loading" ? <p>Проверяем аккаунт...</p> : null}
      {state === "guest" ? <p>Войдите или создайте аккаунт ученика с тем email, на который отправлено приглашение.</p> : null}
      {state === "guest" ? <div className="actions"><Link className="button" href={authHref("/login", returnTo)}>Войти</Link><Link className="button secondary" href={authHref("/register", returnTo)}>Регистрация</Link></div> : null}
      {state === "tutor" ? <p>Приглашение может принять только ученик.</p> : null}
      {state === "student" ? <button type="button" disabled={busy} onClick={accept}>{busy ? "Подключаем..." : "Принять приглашение"}</button> : null}
      {error ? <p className="field-error">{error}</p> : null}
    </main>
  );
}
