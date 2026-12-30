"use client";

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import type { CatalogPage } from "../../shared/api/catalog";
import { ApiError } from "../../shared/api/client";
import { familyApi, type FamilyBillingAccount, type FamilyPayment, type FamilyPaymentDecision, type PendingFamilyPayment } from "../../shared/api/family";
import { ReviewPager } from "../learning-reviews/ReviewUI";
import { EditorDialog } from "../material-library/EditorDialogs";
import { usePolling } from "../messages/usePolling";
import { guardianChildren } from "./guardian-access";
import { BrandMark } from "../ui/Brand";
import { Icon } from "../ui/Icon";
import { FamilyError, familyDate } from "./FamilyUI";
import styles from "./FamilyBilling.module.css";

const rubles = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB"});
const money = (kopecks: number) => rubles.format(kopecks / 100);
const statusLabel: Record<FamilyPayment["status"], string> = {
  pending: "На проверке",
  confirmed: "Подтверждён",
  rejected: "Отклонён"
};

function PaymentAccessError({error, retry, onConfirmed = retry}: {error: unknown; retry?: () => void; onConfirmed?: () => void}) {
  if (error instanceof ApiError && error.code === "billing_reauthentication_required") {
    return <ConfirmBillingAccess onConfirmed={onConfirmed}/>;
  }
  return <FamilyError error={error} retry={retry}/>;
}

function ConfirmBillingAccess({onConfirmed}: {onConfirmed?: () => void}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const password = new FormData(form).get("password");
    if (typeof password !== "string" || !password) return;
    form.reset();
    setBusy(true);
    setError(undefined);
    try {
      await familyApi.confirmBillingAccess(password);
      onConfirmed?.();
    } catch (err) {
      setError(err instanceof ApiError && err.code === "billing_password_invalid" ? new Error("Неверный пароль.") : err);
    } finally {
      setBusy(false);
    }
  }

  return <form className="family-invite-form" onSubmit={submit}>
    <p>Подтвердите пароль, чтобы открыть оплату и чеки.</p>
    <label>Пароль<input type="password" name="password" autoComplete="current-password" required disabled={busy}/></label>
    {error ? <FamilyError error={error}/> : null}
    <button type="submit" disabled={busy}>{busy ? "Проверяем…" : "Подтвердить"}</button>
  </form>;
}

function ReceiptDownload({paymentID}: {paymentID: string}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();

  async function download() {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const blob = await familyApi.downloadReceipt(paymentID);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = blob.type === "image/jpeg" ? "Чек.jpg" : "Чек.png";
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (err) {
      setError(err instanceof ApiError ? err : new Error("Не удалось скачать чек. Повторите попытку."));
    } finally {
      setBusy(false);
    }
  }

  return <div>
    <button type="button" className="secondary" disabled={busy} onClick={() => void download()}>Скачать чек</button>
    {error ? <PaymentAccessError error={error} retry={() => void download()}/> : null}
  </div>;
}

function usePaymentData<T>(load: (signal: AbortSignal) => Promise<T>, revision: number, live = false) {
  const [result, setResult] = useState<{load: typeof load; revision: number; data?: T; error?: unknown}>();
  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).then(data => {
      if (!controller.signal.aborted) setResult({load, revision, data});
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setResult({load, revision, error});
    });
    return () => controller.abort();
  }, [load, revision]);
  const current = result?.load === load && result.revision === revision ? result : undefined;
  usePolling(async signal => {
    function update(next: {data?: T; error?: unknown}) {
      if (signal.aborted) return;
      setResult(previous => previous?.load === load && previous.revision === revision ? {load, revision, ...next} : previous);
    }
    try {
      update({data: await load(signal)});
    } catch (error) {
      if (error instanceof ApiError && [401, 403, 404].includes(error.status)) update({error});
    }
  }, live && current?.data !== undefined, 5000, undefined, false);
  return current;
}

export function FamilyBilling({studentID, guardian, revision = 0}: {studentID: string; guardian?: boolean; revision?: number}) {
  const [refreshCount, setRefreshCount] = useState(0);
  const [sent, setSent] = useState(false);
  const refresh = () => setRefreshCount(count => count + 1);
  const load = useCallback((signal: AbortSignal) => familyApi.billing(studentID, signal), [studentID]);
  const result = usePaymentData(load, revision + refreshCount, true);

  return <section className="family-section" id="billing">
    <header><h2>Оплата и баланс занятий</h2><button type="button" className="secondary" onClick={refresh}>Обновить</button></header>
    {sent ? <p role="status">Чек отправлен преподавателю на проверку.</p> : null}
    {!result ? <p role="status">Загружаем баланс…</p> : null}
    {result?.error ? <PaymentAccessError error={result.error} retry={refresh}/> : null}
    {result?.data?.length === 0 ? <p className="muted">Активных занятий с преподавателями пока нет.</p> : null}
    {result?.data?.map(account => <BillingAccount key={account.relation_id} account={account} guardian={guardian} refresh={refresh}
      onSent={() => { setSent(true); refresh(); }}/>) }
  </section>;
}

function BillingAccount({account, guardian, refresh, onSent}: {account: FamilyBillingAccount; guardian?: boolean; refresh: () => void; onSent: () => void}) {
  const [offset, setOffset] = useState(0);
  const load = useCallback((signal: AbortSignal) => familyApi.payments(account.relation_id, offset, signal), [account.relation_id, offset]);
  const history = usePaymentData(load, 0, true);
  const latestPage = history?.data?.offset === 0 ? history.data : undefined;
  const heading = guardian ? `Баланс · ${account.tutor_name}` : "Баланс занятий";
  const historyID = `payment-history-${account.relation_id}`;
  const formID = `top-up-${account.relation_id}`;
  const canTopUp = guardian && account.price_kopecks !== null && latestPage && !latestPage.items.some(payment => payment.status === "pending");

  return <article className="family-billing-account">
    <div className={`hero-card ${styles.balance}`}>
      <BrandMark decorative />
      <div className="hero-content">
        <h3 className="eyebrow">{heading}</h3>
        <p className={styles.balanceValue}>{account.balance} <span>зан.</span></p>
        <p className="hero-meta">Оплачено {account.credited_lessons} · Проведено {account.used_lessons}</p>
        {account.price_kopecks === null
          ? <p className="hero-topic">Тариф за занятие ещё не задан.</p>
          : <p className="hero-topic">{money(account.price_kopecks)} за занятие</p>}
        <div className="actions hero-actions">
          {canTopUp && <a className="button hero-primary" href={`#${formID}`}><Icon name="plus" size={18} />Пополнить баланс</a>}
          <a className={`button ${canTopUp ? "hero-secondary" : "hero-primary"}`} href={`#${historyID}`}>История оплат</a>
        </div>
      </div>
    </div>
    {canTopUp && account.price_kopecks !== null
      ? <section className={styles.subsection} id={formID}>
          <h3>Пополнение баланса</h3>
          <PaymentForm relationID={account.relation_id} price={account.price_kopecks} onSent={onSent}/>
        </section>
      : null}
    <section className={styles.subsection} id={historyID}>
      <h3>История оплат</h3>
      {!history ? <p role="status">Загружаем историю оплат…</p> : null}
      {history?.error ? <PaymentAccessError error={history.error} retry={refresh}/> : null}
      {history?.data ? <>
        {history.data.total ? <div className="family-rows">{history.data.items.map(payment => <article key={payment.id}>
          <div><strong className={styles.status} data-status={payment.status}>{statusLabel[payment.status]}</strong><PaymentDetails payment={payment}/></div>
          <ReceiptDownload paymentID={payment.id}/>
        </article>)}</div> : <p className="muted">Чеков пока нет.</p>}
        <ReviewPager page={history.data} label="Страницы истории оплат" change={setOffset}/>
      </> : null}
    </section>
  </article>;
}

export type AttachedReceipt = {name: string; load: () => Promise<File>};

function PaymentForm({relationID, price, onSent, attached, onBusy}: {
  relationID: string;
  price: number;
  onSent: () => void;
  attached?: AttachedReceipt;
  onBusy?: (busy: boolean) => void;
}) {
  const [lessons, setLessons] = useState("1");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const requestID = useRef<string | null>(null);
  const sending = useRef(false);
  const count = Number(lessons);
  const validCount = Number.isInteger(count) && count >= 1 && count <= 50;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (sending.current || !validCount) return;
    const selected = attached ? null : new FormData(event.currentTarget).get("receipt");
    sending.current = true;
    setBusy(true);
    onBusy?.(true);
    setError(undefined);
    try {
      const receipt = attached ? await attached.load() : selected;
      if (!(receipt instanceof File) || !receipt.size || receipt.size > 512 * 1024 || !["image/png", "image/jpeg"].includes(receipt.type)) {
        setError(new Error("Выберите изображение чека в формате PNG или JPEG размером до 512 КБ."));
        return;
      }
      requestID.current ??= crypto.randomUUID();
      const bytes = new Uint8Array(await receipt.arrayBuffer());
      let raw = "";
      for (let offset = 0; offset < bytes.length; offset += 16_384) {
        raw += String.fromCharCode(...bytes.subarray(offset, offset + 16_384));
      }
      await familyApi.submitPayment(relationID, {
        request_id: requestID.current, lessons: count, expected_price_kopecks: price, filename: receipt.name, receipt: btoa(raw)
      });
      onSent();
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409
        ? new Error("Чек уже отправлен, есть платёж на проверке или изменился тариф. Обновите данные.")
        : err);
    } finally {
      sending.current = false;
      setBusy(false);
      onBusy?.(false);
    }
  }

  return <>
    <form className="family-invite-form family-payment-form" onSubmit={submit}>
      <fieldset className={styles.packages} disabled={busy}>
        <legend>Пакет занятий</legend>
        <div>
          {[1, 2, 4, 6, 8].map(size => <button key={size} type="button" className="secondary"
            aria-pressed={count === size} onClick={() => { if (lessons !== String(size)) requestID.current = null; setLessons(String(size)); }}>
            <strong>{size}</strong><span>{money(size * price)}</span>
          </button>)}
        </div>
      </fieldset>
      <label>Количество занятий<input type="number" min={1} max={50} step={1} required value={lessons} disabled={busy}
        onChange={event => { requestID.current = null; setLessons(event.target.value); }}/></label>
      {validCount ? <p className={styles.total}><strong>К оплате {money(count * price)}</strong>Переведите сумму по СБП по реквизитам преподавателя и приложите чек.</p> : null}
      {attached ? <p>Чек: <strong>{attached.name}</strong></p> :
        <label>Чек СБП (PNG или JPEG, до 512 КБ)<input name="receipt" type="file" accept="image/png,image/jpeg" required disabled={busy}
          onChange={() => { requestID.current = null; }}/></label>}
      <button type="submit" disabled={busy || !validCount}>{busy ? "Отправляем…" : "Отправить чек на проверку"}</button>
    </form>
    {error ? <PaymentAccessError error={error} onConfirmed={() => setError(undefined)}/> : null}
  </>;
}

export function FamilyReceiptDialog({accountID, attached, onClose, onSent}: {
  accountID: string;
  attached?: AttachedReceipt;
  onClose: () => void;
  onSent?: () => void;
}) {
  const [revision, setRevision] = useState(0);
  const [selectedStudent, setSelectedStudent] = useState("");
  const [selectedRelation, setSelectedRelation] = useState("");
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const refresh = () => setRevision(value => value + 1);
  const loadChildren = useCallback(async (signal: AbortSignal) => Array.from(await guardianChildren(accountID, signal)), [accountID]);
  const children = usePaymentData(loadChildren, revision);
  const studentID = children?.data?.find(([id]) => id === selectedStudent)?.[0] ??
    (children?.data?.length === 1 ? children.data[0][0] : "");
  const loadBilling = useCallback((signal: AbortSignal) => studentID ? familyApi.billing(studentID, signal) : Promise.resolve([]), [studentID]);
  const billing = usePaymentData(loadBilling, revision);
  const available = billing?.data?.filter(account => account.price_kopecks !== null);
  const account = available?.find(item => item.relation_id === selectedRelation) ??
    (available?.length === 1 ? available[0] : undefined);

  return <EditorDialog title="Отправить чек" busy={busy} close={onClose}>
    {sent ? <>
      <p role="status">Чек отправлен преподавателю на проверку.</p>
      <div className="material-dialog-actions"><button type="button" onClick={onClose}>Готово</button></div>
    </> : <>
      {!children ? <p role="status">Загружаем семейные связи…</p> : null}
      {children?.error ? <FamilyError error={children.error} retry={refresh}/> : null}
      {children?.data?.length === 0 ? <p>Отправить чек может родитель с подтверждённой связью. <Link href="/family">Открыть раздел «Семья»</Link></p> : null}
      {children?.data?.length ? <div className="family-invite-form">
        <label>За кого оплата<select value={studentID} disabled={busy} onChange={event => {
          setSelectedStudent(event.target.value);
          setSelectedRelation("");
        }}>
          <option value="">Выберите ребёнка</option>
          {children.data.map(([id, name]) => <option key={id} value={id}>{name}</option>)}
        </select></label>
        {studentID && !billing ? <p role="status">Загружаем занятия и тарифы…</p> : null}
        {studentID && billing?.error ? <PaymentAccessError error={billing.error} retry={refresh}/> : null}
        {studentID && available?.length === 0 ? <p>У выбранного ребёнка пока нет активных занятий с установленным тарифом.</p> : null}
        {studentID && available?.length ? <label>Преподаватель<select value={account?.relation_id ?? ""} disabled={busy}
          onChange={event => setSelectedRelation(event.target.value)}>
          <option value="">Выберите преподавателя</option>
          {available.map(item => <option key={item.relation_id} value={item.relation_id}>{item.tutor_name}</option>)}
        </select></label> : null}
        {account?.price_kopecks != null ? <PaymentForm key={account.relation_id} relationID={account.relation_id} price={account.price_kopecks}
          attached={attached} onBusy={setBusy} onSent={() => { setSent(true); onSent?.(); }}/>: null}
      </div> : null}
    </>}
  </EditorDialog>;
}

export function PendingPayments({revision, refresh}: {revision: number; refresh: () => void}) {
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<PendingFamilyPayment>();
  const [receiptRevision, setReceiptRevision] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [message, setMessage] = useState("");
  const load = useCallback((signal: AbortSignal) => familyApi.pendingPayments(offset, signal), [offset]);
  const result = usePaymentData<CatalogPage<PendingFamilyPayment>>(load, revision, !busy);
  const selectedID = selected?.id;
  const loadReceipt = useCallback((signal: AbortSignal) =>
    selectedID ? familyApi.downloadReceipt(selectedID, signal) : Promise.resolve(null), [selectedID]);
  const receipt = usePaymentData(loadReceipt, receiptRevision);

  async function decide(payment: PendingFamilyPayment, status: FamilyPaymentDecision) {
    if (busy) return;
    const prompt = status === "confirmed" ? `Подтвердить поступление ${money(payment.lessons * payment.price_kopecks)}?` : "Отклонить этот чек?";
    if (!window.confirm(prompt)) return;
    setBusy(true);
    setError(undefined);
    setMessage("");
    try {
      await familyApi.decidePayment(payment.id, status);
      setMessage(status === "confirmed" ? "Оплата подтверждена. Баланс обновлён." : "Чек отклонён.");
      setOffset(0);
      setSelected(undefined);
      refresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setMessage("По этому чеку уже принято решение. Список обновлён.");
        setSelected(undefined);
        refresh();
      } else {
        setError(err);
      }
    } finally {
      setBusy(false);
    }
  }

  return <section className="family-section" id="payment-queue" tabIndex={-1} aria-labelledby="payment-queue-heading">
    <header><h2 id="payment-queue-heading">Чеки на проверку</h2><button type="button" className="secondary" onClick={refresh}>Обновить</button></header>
    {message ? <p role="status">{message}</p> : null}
    {!result ? <p role="status">Загружаем чеки…</p> : null}
    {result?.error ? <PaymentAccessError error={result.error} retry={refresh}/> : null}
    {result?.data ? <>
      {result.data.total === 0 ? <p className="muted">Чеков на проверку нет.</p> : null}
      <div className="family-links">{result.data.items.map(payment => <article key={payment.id}>
        <div><h3>{payment.student_name}</h3><PaymentDetails payment={payment}/></div>
        <div className="actions">
          <button type="button" className="secondary" onClick={() => { setError(undefined); setSelected(payment); }}>Проверить чек</button>
        </div>
      </article>)}</div>
      <ReviewPager page={result.data} label="Страницы чеков на проверку" change={setOffset}/>
    </> : null}
    {selected && <EditorDialog title="Проверка оплаты" busy={busy} close={() => setSelected(undefined)}>
      <div className={styles.review}>
        <section>
          <h3>Скриншот перевода</h3>
          {!receipt ? <p role="status">Загружаем чек…</p> : null}
          {receipt?.error ? <PaymentAccessError error={receipt.error} retry={() => setReceiptRevision(value => value + 1)}/> : null}
          {receipt?.data && <ReceiptImage blob={receipt.data}/>}
        </section>
        <section>
          <h3>Зачисление занятий</h3>
          <strong>{selected.student_name}</strong>
          <PaymentDetails payment={selected}/>
          <p>Сверьте сумму с поступлением в банке.</p>
          {error ? <PaymentAccessError error={error} onConfirmed={() => setError(undefined)}/> : null}
          <div className="material-dialog-actions">
            <button type="button" className="secondary" disabled={busy || !receipt?.data} onClick={() => void decide(selected, "rejected")}>Отклонить чек</button>
            <button type="button" disabled={busy || !receipt?.data} onClick={() => void decide(selected, "confirmed")}>Подтвердить оплату</button>
          </div>
        </section>
      </div>
    </EditorDialog>}
  </section>;
}

function ReceiptImage({blob}: {blob: Blob}) {
  const image = useRef<HTMLImageElement>(null);
  const download = useRef<HTMLAnchorElement>(null);
  useEffect(() => {
    const url = URL.createObjectURL(blob);
    const imageEl = image.current;
    const linkEl = download.current;
    imageEl?.setAttribute("src", url);
    linkEl?.setAttribute("href", url);
    return () => URL.revokeObjectURL(url);
  }, [blob]);
  return <figure className={styles.receiptImage}>
    {/* eslint-disable-next-line @next/next/no-img-element -- private, in-memory receipt */}
    <img ref={image} alt="Чек банковского перевода"/>
    <figcaption><a ref={download} className="inline-link" download={blob.type === "image/jpeg" ? "Чек.jpg" : "Чек.png"}>Скачать чек</a></figcaption>
  </figure>;
}

function PaymentDetails({payment}: {payment: FamilyPayment}) {
  return <><p>Занятий {payment.lessons} · {money(payment.lessons * payment.price_kopecks)}</p><time dateTime={payment.created_at}>{familyDate(payment.created_at)}</time></>;
}
