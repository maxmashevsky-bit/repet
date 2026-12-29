"use client";

import Link from "next/link";
import { createContext, useCallback, useContext, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ApiError, request } from "../../shared/api/client";
import { tutorApplicationGoals } from "../../shared/api/tutor-applications";
import { Icon } from "../ui/Icon";
import styles from "./tutor-application.module.css";

type ApplicationNotice = { version: string; href: string; mode: "inbox" | "smtp" | "unavailable" };

function validNotice(value: ApplicationNotice | null): value is ApplicationNotice {
  return !!value && typeof value.version === "string" && value.version.trim().length > 0 &&
    value.version.length <= 64 && value.href === "/privacy#tutor-application" &&
    ["inbox", "smtp", "unavailable"].includes(value.mode);
}

const applicationPromptKey = "repet.tutor-application.shown";
const panelId = "tutor-application";
const requiredMessages = {
  name: "Укажите, как к вам обращаться.",
  contact: "Оставьте телефон, email или ник в Telegram.",
  goal: "Выберите цель занятий.",
  consent: "Подтвердите согласие на обработку данных.",
};
type RequiredField = keyof typeof requiredMessages;
const ApplicationPanel = createContext<{ open: (trigger: HTMLButtonElement) => void; isOpen: boolean } | null>(null);

export function TutorApplicationButton({ children = "Оставить заявку" }: { children?: ReactNode }) {
  const panel = useContext(ApplicationPanel);
  return <button className="button terracotta" type="button" onClick={(event) => panel?.open(event.currentTarget)} aria-haspopup="dialog" aria-controls={panelId} aria-expanded={panel?.isOpen ?? false}>
    {children} <Icon name="arrow" size={18} />
  </button>;
}

export function TutorApplication({ children, bookingHref }: { children: ReactNode; bookingHref: string }) {
  const panelRef = useRef<HTMLElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const focusOnOpen = useRef(false);
  const seen = useRef(false);
  const submitting = useRef(false);
  const submission = useRef<{ body: string; key: string } | null>(null);
  const [panel, setPanel] = useState({ open: false, expanded: true });
  const [status, setStatus] = useState<"idle" | "sending" | "sent">("idle");
  const [error, setError] = useState("");
  const [invalidField, setInvalidField] = useState<RequiredField | null>(null);
  const [notice, setNotice] = useState<ApplicationNotice | null>(null);
  const [noticeFailed, setNoticeFailed] = useState(false);
  const [noticeAttempt, setNoticeAttempt] = useState(0);

  useEffect(() => {
    if (!panel.open || notice) return;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => {
      controller.abort();
      setNoticeFailed(true);
    }, 12_000);
    request<ApplicationNotice>("/api/v1/tutor-applications/notice", { signal: controller.signal }).then(
      (current) => {
        if (controller.signal.aborted) return;
        if (!validNotice(current)) {
          setNoticeFailed(true);
          return;
        }
        setNoticeFailed(false);
        setNotice(current);
      },
      () => { if (!controller.signal.aborted) setNoticeFailed(true); },
    ).finally(() => window.clearTimeout(timeout));
    return () => {
      window.clearTimeout(timeout);
      controller.abort();
    };
  }, [notice, noticeAttempt, panel.open]);


  const open = useCallback((opener?: HTMLButtonElement) => {
    if (opener) {
      trigger.current = opener;
      focusOnOpen.current = true;
    }
    setNoticeFailed(false);
    setPanel({ open: true, expanded: Boolean(opener) || !window.matchMedia("(max-width: 680px)").matches });
    seen.current = true;
    try {
      sessionStorage.setItem(applicationPromptKey, "1");
    } catch {
      // The in-memory flag still applies when storage is unavailable.
    }
  }, []);

  useEffect(() => {
    try {
      if (sessionStorage.getItem(applicationPromptKey)) return;
    } catch {
      // The timer can still run when storage is unavailable.
    }
    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      if (seen.current) return;
      try {
        await request("/api/v1/me", { signal: controller.signal });
      } catch (error) {
        if (!controller.signal.aborted && !seen.current && error instanceof ApiError && error.status === 401) open();
      }
    }, 10_000);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [open]);

  useEffect(() => {
    if (panel.open && focusOnOpen.current) {
      panelRef.current?.focus({ preventScroll: true });
      focusOnOpen.current = false;
    }
  }, [panel]);

  useEffect(() => {
    if (status !== "sent" || !panel.open) return;
    if (document.activeElement === document.body || panelRef.current?.contains(document.activeElement)) {
      closeButton.current?.focus({ preventScroll: true });
    }
  }, [panel.open, status]);

  function expand() {
    focusOnOpen.current = true;
    setPanel({ open: true, expanded: true });
  }

  function close() {
    if (panelRef.current?.contains(document.activeElement)) trigger.current?.focus({ preventScroll: true });
    setPanel({ ...panel, open: false });
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting.current) return;
    if (!notice) {
      if (!noticeFailed) return;
      setNoticeFailed(false);
      setNoticeAttempt((attempt) => attempt + 1);
      return;
    }
    if (notice.mode === "unavailable") return;
    const form = event.currentTarget;
    const fields = new FormData(form);
    const inInbox = notice.mode === "inbox";
    const payload = {
      name: String(fields.get("name") ?? "").trim(),
      contact: String(fields.get("contact") ?? "").trim(),
      goal: fields.get("goal"),
      grade: inInbox ? String(fields.get("grade") ?? "").trim() : "",
      note: inInbox ? String(fields.get("note") ?? "").trim() : "",
      consent: fields.has("consent"),
      consent_version: notice.version,
    };
    setError("");
    const missing = (Object.keys(requiredMessages) as RequiredField[]).find((field) => !payload[field]);
    setInvalidField(missing ?? null);
    if (missing) {
      form.querySelector<HTMLInputElement>(`input[name="${missing}"]`)?.focus();
      return;
    }

    submitting.current = true;
    setStatus("sending");
    try {
      const body = JSON.stringify(payload);
      if (submission.current?.body !== body) submission.current = { body, key: crypto.randomUUID() };
      const result = await request<{ status: string }>("/api/v1/tutor-applications", {
        method: "POST",
        headers: { "Idempotency-Key": submission.current.key },
        body,
      });
      if (result.status !== "sent") throw new Error("Unexpected application response");
      submission.current = null;
      setStatus("sent");
    } catch (error) {
      if (error instanceof ApiError && error.code === "application_notice_changed") {
        submission.current = null;
        setNotice(null);
        setError("Условия обновились. Прочитайте их и подтвердите согласие заново.");
        setStatus("idle");
        return;
      }
      const status = error instanceof ApiError ? error.status : 0;
      setError(status === 400
        ? "Проверьте имя, контакт и цель занятий."
        : status === 429
          ? "Слишком много попыток. Попробуйте чуть позже."
          : "Пока не удалось отправить заявку. Попробуйте ещё раз или напишите во ВКонтакте.");
      setStatus("idle");
    } finally {
      submitting.current = false;
    }
  }

  function validationAttributes(field: RequiredField) {
    return invalidField === field ? { "aria-invalid": true, "aria-describedby": "tutor-application-error" } : {};
  }

  const loadingNotice = !notice && !noticeFailed;
  const message = noticeFailed
    ? "Не удалось открыть условия заявки. Попробуйте ещё раз."
    : notice?.mode === "unavailable"
    ? "Приём заявок на сайте сейчас недоступен. Напишите преподавателю во ВКонтакте."
    : invalidField ? requiredMessages[invalidField] : error;

  return (
    <ApplicationPanel.Provider value={{ open, isOpen: panel.open }}>
      {children}
      <aside ref={panelRef} id={panelId} className={styles.panel} data-open={panel.open} data-expanded={panel.expanded} inert={!panel.open} role="dialog" aria-labelledby="tutor-application-title" tabIndex={-1} onKeyDown={(event) => {
        if (event.key === "Escape") close();
      }}>
        <button ref={closeButton} className={`icon-button ${styles.close}`} type="button" aria-label="Закрыть анкету" onClick={close}>
          <Icon name="close" size={20} />
        </button>
        <header className={styles.header}>
          <h2 id="tutor-application-title">{status === "sent" ? "Заявка принята" : "Бесплатный пробный урок"}</h2>
          {panel.expanded && status !== "sent" && <p>Познакомимся, разберёмся, где нужна помощь, и наметим план занятий.</p>}
        </header>
        {status === "sent" ? (
          <div className={styles.success} role="status">
            <span className={styles.successIcon}><Icon name="check" size={24} /></span>
            <p>Я свяжусь с вами, чтобы договориться о времени урока.</p>
            <button type="button" className="button secondary" onClick={close}>Готово</button>
          </div>
        ) : (
          <>
            {!panel.expanded && <button className={`button terracotta ${styles.invite}`} type="button" onClick={expand}>Записаться <Icon name="arrow" size={17} /></button>}
            <form className={styles.form} hidden={!panel.expanded} aria-busy={loadingNotice || status === "sending"} noValidate onSubmit={submit} onChange={(event) => {
              if (event.target instanceof HTMLInputElement && event.target.name === invalidField) setInvalidField(null);
            }}>
              <div className={styles.fields}>
                <fieldset className={styles.fieldGroup} disabled={status === "sending"}>
                  <label>Как к вам обращаться<input name="name" autoComplete="name" required maxLength={80} {...validationAttributes("name")} /></label>
                  <label>Телефон, email или @ник в Telegram<input name="contact" required maxLength={120} {...validationAttributes("contact")} /></label>
                  <fieldset className={styles.goals}>
                    <legend>Цель занятий</legend>
                    <div className={styles.options}>
                      {Object.entries(tutorApplicationGoals).map(([value, label]) => <label key={value} className={styles.choice}>
                        <input type="radio" name="goal" value={value} required {...validationAttributes("goal")} />
                        <span>{label}</span>
                      </label>)}
                    </div>
                  </fieldset>
                  {notice?.mode !== "smtp" && notice?.mode !== "unavailable" && <div className={styles.inboxFields} hidden={!notice}>
                    <label><span>Класс или курс <span className={styles.optional}>по желанию</span></span><input name="grade" placeholder="Например, 8 класс" maxLength={40} /></label>
                    <label><span>Комментарий <span className={styles.optional}>по желанию</span></span><textarea name="note" rows={2} maxLength={500} /></label>
                  </div>}
                  {notice && notice.mode !== "unavailable" && <div className={styles.consent} key={notice.version}>
                    <input id="tutor-application-consent" name="consent" type="checkbox" required {...validationAttributes("consent")} />
                    <div><label htmlFor="tutor-application-consent">{notice.mode === "smtp"
                      ? "Согласен на отправку имени, контакта и цели занятий на почту преподавателя."
                      : "Согласен на обработку данных заявки в кабинете преподавателя для ответа."}</label>{" "}
                      <Link href={notice.href} target="_blank" rel="noopener">Условия обработки заявки</Link>
                    </div>
                  </div>}
                </fieldset>
              </div>
              <div className={styles.actions}>
                {message && <p id="tutor-application-error" className={styles.error} role="alert">{message}</p>}
                <button className={`button terracotta ${styles.submit}`} type="submit" disabled={loadingNotice || status === "sending" || notice?.mode === "unavailable"}>
                  {status === "sending" ? "Отправляю…" : loadingNotice ? "Загружаем условия…" :
                    noticeFailed ? "Повторить загрузку условий" : notice?.mode === "unavailable" ?
                      "Приём заявок приостановлен" : "Записаться на бесплатный пробный урок"}
                </button>
                <a className={styles.alternative} href={bookingHref}>Написать во ВКонтакте</a>
              </div>
            </form>
          </>
        )}
      </aside>
    </ApplicationPanel.Provider>
  );
}
