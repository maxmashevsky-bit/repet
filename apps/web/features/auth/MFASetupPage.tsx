"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { FormEvent, useEffect, useState } from "react";
import { ApiError, authApi, productApi } from "../../shared/api/client";
import type { User } from "../../shared/api/types";
import { authHref, internalReturnTo, mfaSetupHref, verificationHref } from "../../shared/lib/auth-navigation";
import { Brand } from "../ui/Brand";

export function MFASetupPage() {
  const router = useRouter();
  const search = useSearchParams();
  const destination = internalReturnTo(search.get("returnTo"));
  const setupHref = mfaSetupHref(destination);
  const [account, setAccount] = useState<User>();
  const [setupKey, setSetupKey] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let active = true;
    productApi.me().then(user => {
      if (!active) return;
      if (user.email_verification_required && !user.email_verified) {
        router.replace(verificationHref(user.id, destination));
      } else {
        setAccount(user);
      }
    }).catch(err => {
      if (!active) return;
      if (err instanceof ApiError && err.status === 401) router.replace(authHref("/login", setupHref));
      else setError("Не удалось проверить аккаунт. Обновите страницу.");
    });
    return () => { active = false; };
  }, [destination, router, setupHref]);

  async function begin(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const result = await authApi.enrollMFA(password);
      setSetupKey(result.setup_key);
      setPassword("");
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) setError("Проверьте пароль или войдите снова.");
      else setError(err instanceof Error ? err.message : "Не удалось начать настройку.");
    } finally {
      setBusy(false);
    }
  }

  async function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const result = await authApi.confirmMFA(code);
      setRecoveryCodes(result.recovery_codes);
      setSetupKey("");
      setCode("");
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) setError("Проверьте код в приложении.");
      else if (err instanceof ApiError && err.status === 422) setError("Настройка истекла. Начните её заново.");
      else setError(err instanceof Error ? err.message : "Не удалось подтвердить настройку.");
    } finally {
      setBusy(false);
    }
  }

  return <main className="legal-page">
    <Brand />
    <h1>Двухфакторная аутентификация</h1>
    {recoveryCodes.length ? <>
      <p>Сохраните резервные коды в безопасном месте. Каждый подходит для одного входа с паролем, если приложение-аутентификатор недоступно.</p>
      <ul>{recoveryCodes.map(item => <li key={item}><code>{item}</code></li>)}</ul>
      <Link className="button" href={destination}>Коды сохранены</Link>
    </> : setupKey ? <form className="form-stack" onSubmit={confirm}>
      <p>Добавьте аккаунт «Репет» в приложение-аутентификатор по ключу. Выберите код, меняющийся по времени.</p>
      <p><code>{setupKey}</code></p>
      <label>Код из приложения<input autoComplete="one-time-code" inputMode="numeric" pattern="[0-9]{6}" maxLength={6} value={code} onChange={event => setCode(event.target.value)} required /></label>
      <button type="submit" disabled={busy}>Включить</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => { setSetupKey(""); setCode(""); setError(""); }}>Начать заново</button>
    </form> : account?.mfa_enabled ? <p>Двухфакторная аутентификация уже включена. <Link href={destination}>Продолжить</Link></p>
      : account?.mfa_available ? <form className="form-stack" onSubmit={begin}>
        <p>Подтвердите пароль, чтобы получить ключ для приложения-аутентификатора.</p>
        <label>Пароль<input autoComplete="current-password" type="password" value={password} onChange={event => setPassword(event.target.value)} required /></label>
        <button type="submit" disabled={busy}>Получить ключ</button>
      </form> : account ? <p>Настройка недоступна для этого аккаунта. <Link href={destination}>Продолжить</Link></p> : !error ? <p role="status">Проверяем аккаунт…</p> : null}
    {error ? <p role="alert" className="field-error">{error}</p> : null}
    {account && !recoveryCodes.length ? <p><Link href={authHref("/login", setupHref)}>Войти в другой аккаунт</Link></p> : null}
  </main>;
}
