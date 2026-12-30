"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { FormEvent, useState, useEffect, useRef, useSyncExternalStore } from "react";
import { authApi, productApi, ApiError } from "../../shared/api/client";
import type { User } from "../../shared/api/types";
import { afterAuthentication, authHref, clearVerificationReturn, dashboardPath, isTutorInvitationDestination, rememberVerificationReturn, verificationReturn } from "../../shared/lib/auth-navigation";
import { telegramOnboardingIntentFromPath, telegramOnboardingRoles } from "../../shared/lib/telegram-onboarding";
import { Brand } from "../ui/Brand";
import { Icon } from "../ui/Icon";

function PublicShell({
  children,
  actionText,
  actionLabel,
  actionHref
}: {
  children: React.ReactNode;
  actionText: string;
  actionLabel: string;
  actionHref: string;
}) {
  return (
    <main className="auth-page">
      <header className="auth-topbar">
        <Brand />
        <div className="auth-top-action">
          <Link className="button secondary" href={actionHref}><span>{actionText} </span>{actionLabel}</Link>
        </div>
      </header>
      <div className="auth-shell">
        <section className="auth-card">{children}</section>
      </div>
      <footer className="auth-footer"><Link href="/privacy">Конфиденциальность</Link><Link href="/terms">Условия использования</Link></footer>
    </main>
  );
}

const subscribeToHydration = () => () => {};

export function RegisterPage() {
  const ready = useSyncExternalStore(subscribeToHydration, () => true, () => false);
  const router = useRouter();
  const search = useSearchParams();
  const returnTo = search.get("returnTo");
  const telegramIntent = telegramOnboardingIntentFromPath(returnTo);
  const invitation = isTutorInvitationDestination(returnTo);
  const loginHref = authHref("/login", returnTo);
  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [acceptTerms, setAcceptTerms] = useState(false);
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLoading(true);
    setError("");
    try {
      const result = await authApi.register({ displayName, email, password, acceptTerms });
      router.push(afterAuthentication(result.user, returnTo, result.verification_email_queued));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Регистрация не удалась");
    } finally {
      setLoading(false);
    }
  }

  return (
    <PublicShell actionText="Уже есть аккаунт?" actionLabel="Войти" actionHref={loginHref}>
      <p className="eyebrow">Добро пожаловать</p>
      <h1>Создайте аккаунт</h1>
      <p className="muted">{invitation || telegramIntent === "tutor" || telegramIntent === "guardian"
        ? "Укажите адрес почты, на который получили приглашение."
        : telegramIntent === "student" ? "Подтвердите почту, чтобы продолжить подключение Telegram."
          : "Преподавательский доступ открывается по приглашению."}</p>
      {telegramIntent ? <p>Подключение Telegram · {telegramOnboardingRoles[telegramIntent]}</p> : null}
      <form method="post" onSubmit={submit} className="form-stack">
        <label>Имя и фамилия<input disabled={!ready} autoComplete="name" value={displayName} onChange={(event) => setDisplayName(event.target.value)} placeholder="Как к вам обращаться" required /></label>
        <label>Электронная почта<input disabled={!ready} autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} placeholder="name@example.com" type="email" required /></label>
        <label>
          Пароль
          <span className="password-row">
            <input disabled={!ready} autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder="Не менее 8 символов" type={showPassword ? "text" : "password"} minLength={8} required />
            <button type="button" className="password-toggle" aria-label={showPassword ? "Скрыть пароль" : "Показать пароль"} onClick={() => setShowPassword((value) => !value)}>
              <Icon name="eye" />
            </button>
          </span>
        </label>
        <label className="check-row">
          <input type="checkbox" disabled={!ready} checked={acceptTerms} onChange={(event) => setAcceptTerms(event.target.checked)} />
          <span>Я принимаю <Link href="/terms">условия использования</Link> и <Link href="/privacy">политику конфиденциальности</Link></span>
        </label>
        {error ? <p className="field-error" role="alert">{error}</p> : null}
        <button type="submit" disabled={!ready || loading || !acceptTerms}>{loading ? "Создаём..." : "Создать аккаунт"}</button>
      </form>
      <p className="centered"><Link className="button secondary" href={loginHref}>Уже есть аккаунт? Войти</Link></p>
    </PublicShell>
  );
}

export function LoginPage() {
  const router = useRouter();
  const search = useSearchParams();
  const returnTo = search.get("returnTo");
  const telegramIntent = telegramOnboardingIntentFromPath(returnTo);
  const registerHref = authHref("/register", returnTo);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [mfaCode, setMFACode] = useState("");
  const [mfaRequired, setMFARequired] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLoading(true);
    setError("");
    try {
      const result = await authApi.login({ email, password, mfa_code: mfaRequired ? mfaCode.trim() : undefined });
      router.push(afterAuthentication(result.user, returnTo));
    } catch (err) {
      if (err instanceof ApiError && err.code === "mfa_required") {
        setMFARequired(true);
      } else if (err instanceof ApiError && err.status === 401) {
        setError(mfaRequired ? "Проверьте пароль и одноразовый код." : "Проверьте почту и пароль.");
      } else {
        setError(err instanceof Error ? err.message : "Не удалось войти.");
      }
    } finally {
      setLoading(false);
    }
  }

  return (
    <PublicShell actionText="Нет аккаунта?" actionLabel="Создать" actionHref={registerHref}>
      <p className="eyebrow">Вход</p>
      <h1>Вход в аккаунт</h1>
      {telegramIntent ? <p className="muted">Подключение Telegram · {telegramOnboardingRoles[telegramIntent]}</p> : null}
      <form onSubmit={submit} className="form-stack">
        <label>Электронная почта<input autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} type="email" readOnly={mfaRequired} required /></label>
        <label>Пароль<input autoComplete="current-password" value={password} onChange={(event) => setPassword(event.target.value)} type="password" readOnly={mfaRequired} required /></label>
        {mfaRequired ? <>
          <label>Код из приложения или резервный код<input autoComplete="one-time-code" value={mfaCode} onChange={(event) => setMFACode(event.target.value)} maxLength={32} required /></label>
          <button className="secondary" type="button" onClick={() => { setMFARequired(false); setMFACode(""); setPassword(""); setError(""); }}>Войти с другой почтой</button>
        </> : null}
        {error ? <p className="field-error" role="alert">{error}</p> : null}
        <button type="submit" disabled={loading}>{loading ? "Входим..." : "Войти"}</button>
      </form>
      <p className="centered"><Link href="/forgot-password">Забыли пароль?</Link></p>
      <p className="centered">Нет аккаунта? <Link href={registerHref}>Создать</Link></p>
    </PublicShell>
  );
}

export function ForgotPasswordPage() {
  const [email, setEmail] = useState("");
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    try {
      await authApi.forgotPassword(email);
      setDone(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось отправить письмо");
    }
  }

  return (
    <PublicShell actionText="Вспомнили пароль?" actionLabel="Войти" actionHref="/login">
      <h1>Восстановление пароля</h1>
      {done ? <p className="notice">Запрос принят. Если адрес связан с аккаунтом, проверьте почту и папку «Спам». Ранее полученный код действует 30 минут. <Link href="/reset-password">Ввести код</Link></p> : null}
      <form onSubmit={submit} className="form-stack">
        <label>Электронная почта<input autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} type="email" required /></label>
        {error ? <p className="field-error" role="alert">{error}</p> : null}
        <button type="submit">Отправить инструкцию</button>
      </form>
    </PublicShell>
  );
}

export function ResetPasswordPage() {
  const [token, setToken] = useState("");
  const [password, setPassword] = useState("");
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    try {
      await authApi.resetPassword(token, password);
      setDone(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось сменить пароль");
    }
  }

  return (
    <PublicShell actionText="Вернуться ко входу" actionLabel="Войти" actionHref="/login">
      <h1>Новый пароль</h1>
      {done ? <p className="notice">Пароль изменён. <Link href="/login">Войти</Link></p> : null}
      <form onSubmit={submit} className="form-stack">
        <label>Код восстановления<input autoComplete="one-time-code" value={token} onChange={(event) => setToken(event.target.value)} required /></label>
        <label>Новый пароль<input autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} type="password" minLength={8} required /></label>
        {error ? <p className="field-error" role="alert">{error}</p> : null}
        <button type="submit">Сохранить пароль</button>
      </form>
    </PublicShell>
  );
}

export function VerifyEmailPage() {
  const router = useRouter();
  const search = useSearchParams();
  const [user, setUser] = useState<User | null>(null);
  const [ready, setReady] = useState(false);
  const [token, setToken] = useState("");
  const emailLinkToken = useRef("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [destination, setDestination] = useState(dashboardPath);
  const [error, setError] = useState(search.get("sent") === "0" ? "Запросите письмо для подтверждения почты." : "");
  const [notice, setNotice] = useState(search.get("sent") === "1" ? "Запрос на письмо принят. Проверьте входящие и папку «Спам»." : "");
  const [retryAt, setRetryAt] = useState(0);
  const [cooldown, setCooldown] = useState(0);

  useEffect(() => {
    const linkToken = new URLSearchParams(window.location.hash.slice(1)).get("token");
    if (linkToken) {
      emailLinkToken.current = linkToken;
      history.replaceState(history.state, "", window.location.pathname + window.location.search);
    }
    let active = true;
    productApi.me().then(account => {
      if (!active) return;
      setUser(account);
      setDestination(verificationReturn(account.id, new URLSearchParams(window.location.search)));
      if (account.email_verified) {
        setDone(true);
        setError("");
      }
    }).catch(err => {
      if (active && !(err instanceof ApiError && err.status === 401)) setError("Не удалось загрузить аккаунт. Обновите страницу.");
    }).finally(() => {
      if (!active) return;
      setToken(emailLinkToken.current);
      setReady(true);
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!retryAt) return;
    const timer = setInterval(() => {
      const remaining = Math.max(0, Math.ceil((retryAt - Date.now()) / 1000));
      setCooldown(remaining);
      if (remaining === 0) clearInterval(timer);
    }, 1000);
    return () => clearInterval(timer);
  }, [retryAt]);

  function waitUntil(deadline: number) {
    setRetryAt(deadline);
    setCooldown(Math.max(0, Math.ceil((deadline - Date.now()) / 1000)));
  }

  async function confirm(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const result = await authApi.verifyEmail(token);
      setUser(result.user);
      setDestination(verificationReturn(result.user.id, search));
      setDone(true);
      emailLinkToken.current = "";
      setToken("");
    } catch {
      setError("Ссылка недействительна, истекла или относится к другому аккаунту. Запросите новое письмо.");
    } finally {
      setBusy(false);
    }
  }

  async function resend() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const result = await authApi.resendVerification();
      if (result.status === "verified") {
        setDone(true);
        return;
      }
      if (user) rememberVerificationReturn(user.id, destination);
      setNotice("Запрос на письмо принят. После получения откройте ссылку из письма.");
      waitUntil(Date.now() + 60_000);
    } catch (err) {
      if (err instanceof ApiError && err.status === 429) {
        setError("Достигнут лимит запросов. Повторная отправка станет доступна после ожидания.");
        waitUntil(Math.max(Date.now() + 1000, err.retryAt ?? Date.now() + 60_000));
      } else if (err instanceof ApiError && err.status === 409) {
        setError("Письмо уже запрашивали. Подождите минуту перед повторной отправкой.");
        waitUntil(Date.now() + 60_000);
      } else {
        setError("Не удалось отправить письмо. Попробуйте позже или сообщите администратору.");
      }
    } finally {
      setBusy(false);
    }
  }

  function continueToDestination() {
    if (user) clearVerificationReturn(user.id);
    router.replace(user ? afterAuthentication(user, destination) : destination);
  }

  const tutorInvitation = isTutorInvitationDestination(destination);
  const invitationDestination = destination.startsWith("/invite/") || tutorInvitation;
  const telegramIntent = telegramOnboardingIntentFromPath(destination);
  const continueLabel = invitationDestination ? "Вернуться к приглашению" : telegramIntent ? "Продолжить подключение Telegram"
    : destination === dashboardPath ? "Открыть кабинет" : "Продолжить";

  return (
    <PublicShell actionText="Другой аккаунт?" actionLabel="Войти" actionHref="/login">
      <p className="eyebrow">Безопасность аккаунта</p>
      <h1>{done ? "Почта подтверждена" : "Подтвердите почту"}</h1>
      {!ready ? <p role="status">Загружаем...</p> : done ? <>
        <p>{tutorInvitation ? "Теперь можно принять приглашение для преподавателя."
          : telegramIntent ? "Вернитесь к подключению Telegram." : "Теперь можно перейти к занятиям."}</p>
        <button onClick={continueToDestination}>{continueLabel}</button>
      </> : !user ? (
        <p>Войдите в аккаунт, для которого пришло письмо, затем снова откройте ссылку из письма. <Link href={authHref("/login", "/verify-email")}>Войти</Link></p>
      ) : (
        <div className="form-stack">
          <p className="muted">Отправим ссылку на <strong>{user.email}</strong>. Откройте её в этом браузере и подтвердите адрес.</p>
          {notice ? <p className="notice" role="status">{notice}</p> : null}
          {token ? <form onSubmit={confirm}><button disabled={busy} type="submit">{busy ? "Подтверждаем..." : "Подтвердить электронную почту"}</button></form> : null}
          <button className="secondary" disabled={busy || cooldown > 0} onClick={resend}>
            {cooldown > 0 ? `Повторить через ${cooldown} с` : busy ? "Отправляем..." : "Отправить письмо ещё раз"}
          </button>
        </div>
      )}
      {error ? <p role="alert" className="field-error">{error}</p> : null}
    </PublicShell>
  );
}
