"use client";

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import type { CatalogPage } from "../../shared/api/catalog";
import { ApiError } from "../../shared/api/client";
import { familyApi, type FamilyBillingAccount, type FamilyPayment, type FamilyPaymentDecision, type PendingFamilyPayment } from "../../shared/api/family";
import { ReviewPager } from "../learning-reviews/ReviewUI";
import { FamilyError, familyDate } from "./FamilyUI";

const rubles = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB"});
const money = (kopecks: number) => rubles.format(kopecks / 100);
const statusLabel: Record<FamilyPayment["status"], string> = {
  pending: "На проверке",
  confirmed: "Подтверждён",
  rejected: "Отклонён"
};

function usePaymentData<T>(load: (signal: AbortSignal) => Promise<T>, revision: number) {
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
  return result?.load === load && result.revision === revision ? result : undefined;
}

export function FamilyBilling({studentID, guardian, revision = 0}: {studentID: string; guardian?: boolean; revision?: number}) {
  const [refreshCount, setRefreshCount] = useState(0);
  const [sent, setSent] = useState(false);
  const refresh = () => setRefreshCount(count => count + 1);
  const load = useCallback((signal: AbortSignal) => familyApi.billing(studentID, signal), [studentID]);
  const result = usePaymentData(load, revision + refreshCount);

  return <section className="family-section" id="billing">
    <header><h2>Оплата и баланс занятий</h2><button type="button" className="secondary" onClick={refresh}>Обновить</button></header>
    {sent ? <p role="status">Чек отправлен преподавателю на проверку.</p> : null}
    {!result ? <p role="status">Загружаем баланс…</p> : null}
    {result?.error ? <FamilyError error={result.error} retry={refresh}/> : null}
    {result?.data?.length === 0 ? <p className="muted">Активных занятий с преподавателями пока нет.</p> : null}
    {result?.data?.map(account => <BillingAccount key={account.relation_id} account={account} guardian={guardian} refresh={refresh}
      onSent={() => { setSent(true); refresh(); }}/>) }
  </section>;
}

function BillingAccount({account, guardian, refresh, onSent}: {account: FamilyBillingAccount; guardian?: boolean; refresh: () => void; onSent: () => void}) {
  const [offset, setOffset] = useState(0);
  const load = useCallback((signal: AbortSignal) => familyApi.payments(account.relation_id, offset, signal), [account.relation_id, offset]);
  const history = usePaymentData(load, 0);
  const latestPage = history?.data?.offset === 0 ? history.data : undefined;
  return <article className="family-billing-account">
    {guardian ? <h3>{account.tutor_name}</h3> : null}
    <p><strong>Баланс занятий {account.balance}</strong> · Оплачено {account.credited_lessons} · Проведено {account.used_lessons}</p>
    {account.price_kopecks === null ? <p className="muted">Тариф за занятие ещё не задан.</p> : <p>Тариф {money(account.price_kopecks)} за занятие</p>}
    {guardian && account.price_kopecks !== null && latestPage && !latestPage.items.some(payment => payment.status === "pending")
      ? <PaymentForm relationID={account.relation_id} price={account.price_kopecks} onSent={onSent}/>
      : null}
    {!history ? <p role="status">Загружаем историю оплат…</p> : null}
    {history?.error ? <FamilyError error={history.error} retry={refresh}/> : null}
    {history?.data ? <>
      {history.data.total ? <div className="family-rows">{history.data.items.map(payment => <article key={payment.id}>
        <div><strong>{statusLabel[payment.status]}</strong><PaymentDetails payment={payment}/></div>
        <a className="inline-link" href={familyApi.receiptPath(payment.id)} download>Скачать чек</a>
      </article>)}</div> : <p className="muted">Чеков пока нет.</p>}
      <ReviewPager page={history.data} label="Страницы истории оплат" change={setOffset}/>
    </> : null}
  </article>;
}

function PaymentForm({relationID, price, onSent}: {relationID: string; price: number; onSent: () => void}) {
  const [lessons, setLessons] = useState("1");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const requestID = useRef<string | null>(null);
  const count = Number(lessons);
  const validCount = Number.isInteger(count) && count >= 1 && count <= 50;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !validCount) return;
    const receipt = new FormData(event.currentTarget).get("receipt");
    if (!(receipt instanceof File) || !receipt.size || receipt.size > 512 * 1024 || !["image/png", "image/jpeg"].includes(receipt.type)) {
      setError(new Error("Выберите изображение чека в формате PNG или JPEG размером до 512 КБ."));
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      requestID.current ??= crypto.randomUUID();
      const bytes = new Uint8Array(await receipt.arrayBuffer());
      const encoded = btoa(Array.from(bytes, byte => String.fromCharCode(byte)).join(""));
      await familyApi.submitPayment(relationID, {
        request_id: requestID.current, lessons: count, expected_price_kopecks: price, filename: receipt.name, receipt: encoded
      });
      onSent();
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409
        ? new Error("Чек уже отправлен, есть платёж на проверке или изменился тариф. Обновите данные.")
        : err);
    } finally {
      setBusy(false);
    }
  }

  return <form className="family-invite-form family-payment-form" onSubmit={submit}>
    <label>Количество занятий<input type="number" min={1} max={50} step={1} required value={lessons} disabled={busy}
      onChange={event => { requestID.current = null; setLessons(event.target.value); }}/></label>
    {validCount ? <p>К оплате {money(count * price)}. Переведите сумму по СБП по реквизитам преподавателя и приложите чек.</p> : null}
    <label>Чек СБП (PNG или JPEG, до 512 КБ)<input name="receipt" type="file" accept="image/png,image/jpeg" required disabled={busy}
      onChange={() => { requestID.current = null; }}/></label>
    {error ? <FamilyError error={error}/> : null}
    <button type="submit" disabled={busy || !validCount}>{busy ? "Отправляем…" : "Отправить чек на проверку"}</button>
  </form>;
}

export function PendingPayments({revision, refresh}: {revision: number; refresh: () => void}) {
  const [offset, setOffset] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [message, setMessage] = useState("");
  const load = useCallback((signal: AbortSignal) => familyApi.pendingPayments(offset, signal), [offset]);
  const result = usePaymentData<CatalogPage<PendingFamilyPayment>>(load, revision);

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
      refresh();
    } catch (err) {
      setError(err instanceof ApiError && err.status === 409 ? new Error("По этому чеку уже принято решение. Обновите список.") : err);
    } finally {
      setBusy(false);
    }
  }

  return <section className="family-section" id="payment-queue">
    <header><h2>Чеки на проверку</h2><button type="button" className="secondary" onClick={refresh}>Обновить</button></header>
    {message ? <p role="status">{message}</p> : null}
    {error ? <FamilyError error={error}/> : null}
    {!result ? <p role="status">Загружаем чеки…</p> : null}
    {result?.error ? <FamilyError error={result.error} retry={refresh}/> : null}
    {result?.data ? <>
      {result.data.total === 0 ? <p className="muted">Чеков на проверку нет.</p> : null}
      <div className="family-links">{result.data.items.map(payment => <article key={payment.id}>
        <div><h3>{payment.student_name}</h3><PaymentDetails payment={payment}/></div>
        <div className="actions">
          <a className="inline-link" href={familyApi.receiptPath(payment.id)} download>Скачать чек</a>
          <button type="button" disabled={busy} onClick={() => void decide(payment, "confirmed")}>Подтвердить оплату</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void decide(payment, "rejected")}>Отклонить чек</button>
        </div>
      </article>)}</div>
      <ReviewPager page={result.data} label="Страницы чеков на проверку" change={setOffset}/>
    </> : null}
  </section>;
}

function PaymentDetails({payment}: {payment: FamilyPayment}) {
  return <><p>Занятий {payment.lessons} · {money(payment.lessons * payment.price_kopecks)}</p><time dateTime={payment.created_at}>{familyDate(payment.created_at)}</time></>;
}
