"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { productApi } from "../../shared/api/client";
import type { User } from "../../shared/api/types";
import { authHref, mfaSetupHref, verificationHref } from "../../shared/lib/auth-navigation";
import { telegramInvitationHref, telegramOnboardingPath, telegramOnboardingRoles, type TelegramOnboardingIntent } from "../../shared/lib/telegram-onboarding";
import { guardianChildren } from "../family/guardian-access";
import { NotificationChannelIcon } from "../notifications/NotificationChannelIcon";
import { NotificationChannelSettings } from "./NotificationChannelSettings";

const invitationInstructions = {
  student: "Попросите преподавателя прислать приглашение на занятия. Откройте его и подтвердите связь.",
  guardian: "Откройте приглашение в семейный кабинет с почтой, на которую оно выдано. Для подключения нужен подтверждённый доступ к ребёнку.",
  tutor: "Попросите владельца «Репета» прислать личное приглашение для преподавателя на почту этого аккаунта.",
} satisfies Record<TelegramOnboardingIntent, string>;

function InvitationStep({ intent, retry }: { intent: TelegramOnboardingIntent; retry?: () => void }) {
  const router = useRouter();
  const [link, setLink] = useState("");
  const [error, setError] = useState("");

  function openInvitation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const href = telegramInvitationHref(link, window.location.origin, intent);
    if (href) router.push(href);
    else setError("Вставьте ссылку на приглашение для выбранной роли с этого сайта «Репет».");
  }

  return <>
    <p>{invitationInstructions[intent]}</p>
    <form className="form-stack" onSubmit={openInvitation}>
      <label>Ссылка на приглашение<input value={link} autoComplete="off" spellCheck={false} required maxLength={512}
        onChange={event => { setLink(event.target.value); setError(""); }} /></label>
      {error ? <p className="field-error" role="alert">{error}</p> : null}
      <div className="actions">
        <button type="submit">Открыть приглашение</button>
        {retry ? <button type="button" className="secondary" onClick={retry}>Проверить связь</button> : null}
      </div>
    </form>
  </>;
}

function OnboardingStep({ intent, children }: { intent: TelegramOnboardingIntent; children: ReactNode }) {
  return <section id="telegram" tabIndex={-1} className="panel form-stack notification-settings-card" aria-labelledby="telegram-heading">
    <h3 id="telegram-heading"><NotificationChannelIcon channel="telegram" />Telegram</h3>
    <p><strong>Подключение · {telegramOnboardingRoles[intent]}</strong></p>
    {children}
  </section>;
}

export function TelegramOnboardingSettings({ intent, user }: { intent: TelegramOnboardingIntent; user: User }) {
  const router = useRouter();
  const returnTo = telegramOnboardingPath(intent);
  const [revision, setRevision] = useState(0);
  const [access, setAccess] = useState<{ revision: number; status: "active" | "missing" | "error" }>();
  const needsRelation = user.email_verified && (intent === "guardian" || intent === "student" && user.role === "student");
  const retry = () => setRevision(value => value + 1);

  useEffect(() => {
    if (!needsRelation) return;
    const controller = new AbortController();
    const { signal } = controller;
    const result = intent === "guardian" ? guardianChildren(user.id, signal, true).then(children => children.size > 0)
      : productApi.relations(signal).then(relations => relations.some(relation => relation.status === "active" && relation.student_id === user.id));
    result.then(active => {
      if (!signal.aborted) setAccess({ revision, status: active ? "active" : "missing" });
    }).catch(() => {
      if (!signal.aborted) setAccess({ revision, status: "error" });
    });
    return () => controller.abort();
  }, [intent, needsRelation, revision, user.id]);

  let step: ReactNode;
  if (!user.email_verified) {
    step = <><p>Подтвердите адрес почты этого аккаунта.</p><button type="button"
      onClick={() => router.push(verificationHref(user.id, returnTo))}>Подтвердить почту</button></>;
  } else if (intent === "tutor" && user.role !== "tutor") {
    step = <InvitationStep intent={intent} />;
  } else if (intent === "tutor" && !user.mfa_enabled) {
    step = <>
      <p>Включите двухфакторную аутентификацию, чтобы пользоваться меню преподавателя в Telegram.</p>
      {user.mfa_available ? <Link className="button" href={mfaSetupHref(returnTo)}>Настроить защиту входа</Link>
        : <p className="field-error">Настройка защиты входа сейчас недоступна. Обратитесь к владельцу «Репета».</p>}
    </>;
  } else if (intent === "student" && user.role !== "student") {
    step = <p>Войдите в аккаунт ученика, чтобы принять приглашение на занятия и подключить Telegram.</p>;
  } else if (needsRelation && access?.revision !== revision) {
    step = <p role="status">Проверяем приглашение…</p>;
  } else if (needsRelation && access?.status === "error") {
    step = <><p className="field-error" role="alert">Не удалось проверить связь.</p>
      <button type="button" className="secondary" onClick={retry}>Повторить проверку</button></>;
  } else if (needsRelation && access?.status === "missing") {
    step = <InvitationStep intent={intent} retry={retry} />;
  } else {
    return <NotificationChannelSettings channel="telegram" timezone={user.timezone} telegramIntent={intent} />;
  }

  return <OnboardingStep intent={intent}>
    {step}
    <Link href={authHref("/login", returnTo)}>Войти в другой аккаунт</Link>
  </OnboardingStep>;
}
