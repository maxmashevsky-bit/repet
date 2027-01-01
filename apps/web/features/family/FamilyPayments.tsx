"use client";

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import Link from "next/link";
import type { CatalogPage } from "../../shared/api/catalog";
import { ApiError } from "../../shared/api/client";
import { familyApi, type FamilyBillingAccount, type FamilyPayment, type Reconciliation, type PendingFamilyPayment, type RefundRequest } from "../../shared/api/family";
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

export function FamilyBilling({studentID, guardian, self, revision = 0}: {studentID: string; guardian?: boolean; self?: boolean; revision?: number}) {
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
    {result?.data?.map(account => <BillingAccount key={account.relation_id} account={account} guardian={guardian} self={self} refresh={refresh}
      onSent={() => { setSent(true); refresh(); }}/>) }
  </section>;
}

function BillingAccount({account, guardian, self, refresh, onSent}: {account: FamilyBillingAccount; guardian?: boolean; self?: boolean; refresh: () => void; onSent: () => void}) {
  const [offset, setOffset] = useState(0);
  const [historyRevision, setHistoryRevision] = useState(0);
  const load = useCallback((signal: AbortSignal) => familyApi.payments(account.relation_id, offset, signal), [account.relation_id, offset]);
  const history = usePaymentData(load, historyRevision, true);
  const latestPage = history?.data?.offset === 0 ? history.data : undefined;
  const heading = guardian || self ? `Баланс · ${account.tutor_name}` : "Баланс занятий";
  const historyID = `payment-history-${account.relation_id}`;
  const formID = `top-up-${account.relation_id}`;
  const canTopUp = (guardian || (self && account.self_payment)) && account.price_kopecks !== null && latestPage && !latestPage.items.some(payment => payment.status === "pending");

  return <article className="family-billing-account">
    <div className={`hero-card ${styles.balance}`}>
      <BrandMark decorative />
      <div className="hero-content">
        <h3 className="eyebrow">{heading}</h3>
        <p className={styles.balanceValue}>{account.balance} <span>зан.</span></p>
        <p className="hero-meta">Оплачено {account.credited_lessons} · Проведено {account.used_lessons}</p>
        <p className="hero-meta">Остаток {money(account.remaining_kopecks)}</p>
        {account.price_kopecks === null
          ? <p className="hero-topic">Тариф за занятие ещё не задан.</p>
          : <p className="hero-topic">{money(account.price_kopecks)} за занятие</p>}
        <div className="actions hero-actions">
          {canTopUp && <a className="button hero-primary" href={`#${formID}`}><Icon name="plus" size={18} />Пополнить баланс</a>}
          <a className={`button ${canTopUp ? "hero-secondary" : "hero-primary"}`} href={`#${historyID}`}>История оплат</a>
        </div>
      </div>
    </div>
    {account.unpaid>0 && <p>Ожидают оплаты · {account.unpaid} на сумму {money(account.debt_kopecks)}</p>}
    {account.pending_kopecks>0 && <p role="status">На проверке {money(account.pending_kopecks)}. Повторно переводить не нужно.</p>}
    {!guardian && !self && <AccountSettings key={account.billing_revision} account={account} refresh={refresh}/>}
    {self && !account.self_payment && <p className="muted">Самостоятельную оплату может подключить преподаватель.</p>}
    {account.history?.length>0 && <details><summary>Последние занятия и списания</summary>
      {account.history.map(h=><p key={h.lesson_id}>{familyDate(h.at)} · {h.kind==="free"?"Без списания":h.kind==="paid"?"Списано "+money(h.amount_kopecks):"К оплате "+money(h.amount_kopecks)}</p>)}
    </details>}
    {canTopUp && account.price_kopecks !== null
      ? <section className={styles.subsection} id={formID}>
          <h3>Пополнение баланса</h3>
          <PaymentForm key={account.billing_revision+"-"+account.price_kopecks} account={account} relationID={account.relation_id} price={account.price_kopecks} onSent={onSent}/>
        </section>
      : null}
    <section className={styles.subsection} id={historyID}>
      <h3>История оплат</h3>
      {!history ? <p role="status">Загружаем историю оплат…</p> : null}
      {history?.error ? <PaymentAccessError error={history.error} retry={refresh}/> : null}
      {history?.data ? <>
        {history.data.total ? <div className="family-rows">{history.data.items.map(payment => <article key={payment.id}>
          <div><strong className={styles.status} data-status={payment.status}>{statusLabel[payment.status]}</strong><PaymentDetails payment={payment}/></div>
          <div className="actions">
            <ReceiptDownload paymentID={payment.id}/>
            {(guardian || self) && payment.status === "confirmed" &&
              <RefundButton payment={payment} refresh={() => setHistoryRevision(value => value + 1)} />}
          </div>
        </article>)}</div> : <p className="muted">Чеков пока нет.</p>}
        <ReviewPager page={history.data} label="Страницы истории оплат" change={setOffset}/>
      </> : null}
    </section>
  </article>;
}

function RefundButton({payment, refresh}: {payment: FamilyPayment; refresh: () => void}) {
  const [busy, setBusy] = useState(false);
  const [requested, setRequested] = useState(false);
  const [error, setError] = useState<unknown>();
  const gate = useRef(false);

  async function send() {
    if (gate.current || !window.confirm("Передать преподавателю запрос на возврат по этой оплате?")) return;
    gate.current = true;
    setBusy(true);
    setError(undefined);
    try {
      await familyApi.requestRefund(payment.id);
      setRequested(true);
      refresh();
    } catch (reason) {
      setError(reason);
    } finally {
      gate.current = false;
      setBusy(false);
    }
  }

  return <>
    {requested || payment.refund_requested ? <span role="status">Запрос передан преподавателю</span> :
      <button className="secondary" type="button" disabled={busy} onClick={() => void send()}>{busy ? "Отправляем…" : "Запросить возврат"}</button>}
    {error ? <PaymentAccessError error={error} onConfirmed={() => setError(undefined)}/> : null}
  </>;
}

function RefundResolutionDialog({ item, close, refresh }: { item: RefundRequest; close: () => void; refresh: () => void }) {
  const [decision, setDecision] = useState<"returned" | "declined">("returned");
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const gate = useRef(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (gate.current) return;
    const match = /^(\d+)(?:[.,](\d{1,2}))?$/.exec(amount.trim());
    const kopecks = decision === "declined" ? 0 : match
      ? Number(match[1]) * 100 + Number((match[2] ?? "").padEnd(2, "0"))
      : NaN;
    if (decision === "returned" && (!Number.isSafeInteger(kopecks) || kopecks <= 0 || kopecks > item.received_kopecks)) {
      setError(new Error("Введите сумму фактического перевода, не превышающую сумму оплаты."));
      return;
    }
    gate.current = true;
    setBusy(true);
    setError(undefined);
    try {
      await familyApi.resolveRefund(item.payment_id, { decision, returned_kopecks: kopecks, reason: reason.trim() });
      close();
      refresh();
    } catch (reason) {
      setError(reason);
    } finally {
      gate.current = false;
      setBusy(false);
    }
  }

  return <EditorDialog title="Результат возврата" close={close} busy={busy}>
    <form className="form-stack" onSubmit={submit}>
      <p>Укажите результат уже принятого решения. Запись не переводит деньги и не меняет остаток занятий.</p>
      <label>Решение<select value={decision} disabled={busy} onChange={event => setDecision(event.target.value === "declined" ? "declined" : "returned")}>
        <option value="returned">Деньги переведены вручную</option>
        <option value="declined">Отказано</option>
      </select></label>
      {decision === "returned" && <label>Фактическая сумма возврата, ₽
        <input value={amount} onChange={event => setAmount(event.target.value)} inputMode="decimal" maxLength={14} disabled={busy} required />
      </label>}
      <label>Основание<textarea value={reason} onChange={event => setReason(event.target.value)} maxLength={500} disabled={busy} required /></label>
      {error ? <PaymentAccessError error={error} onConfirmed={() => setError(undefined)}/> : null}
      <button type="submit" disabled={busy || !reason.trim()}>Сохранить результат</button>
    </form>
  </EditorDialog>;
}

function RefundRequests({revision, refresh}: {revision: number; refresh: () => void}) {
  const [resolving, setResolving] = useState<RefundRequest>();
  const [offset, setOffset] = useState(0);
  const load = useCallback((signal: AbortSignal) => familyApi.refundRequests(offset, signal), [offset]);
  const result = usePaymentData(load, revision);
  const section = useRef<HTMLElement>(null);

  useEffect(() => {
    if (location.hash !== "#refund-requests" && new URLSearchParams(location.search).get("view") !== "refunds") return;
    section.current?.focus({preventScroll:true});
    section.current?.scrollIntoView({block:"start"});
  }, []);

  return <section ref={section} className="family-section" id="refund-requests" tabIndex={-1} aria-labelledby="refund-requests-title">
    <header><h2 id="refund-requests-title">Запросы на возврат</h2><button className="secondary" type="button" onClick={refresh}>Обновить</button></header>
    {!result && <p role="status">Загружаем запросы…</p>}
    {result?.error ? <FamilyError error={result.error} retry={refresh}/> : null}
    {result?.data && <>
      {result.data.items.length ? <div className="family-rows">{result.data.items.map(item => <article key={item.payment_id}>
        <div><h3>{item.student_name}</h3><p>Плательщик — {item.payer_name}</p><time dateTime={item.created_at}>{familyDate(item.created_at)}</time></div>
        <div className="actions"><ReceiptDownload paymentID={item.payment_id}/>
          {item.resolution ? <span role="status">{item.resolution === "declined" ? "Отказано" : `Возвращено ${money(item.returned_kopecks ?? 0)}`}</span>
            : <button className="secondary" type="button" onClick={() => setResolving(item)}>Записать решение</button>}
        </div>
      </article>)}</div> : <p className="muted">Запросов пока нет.</p>}
      <ReviewPager page={result.data} label="Страницы запросов на возврат" change={setOffset}/>
      {resolving && <RefundResolutionDialog item={resolving} close={() => setResolving(undefined)} refresh={refresh}/> }
    </>}
  </section>;
}

export type AttachedReceipt = {name: string; load: () => Promise<File>};

function PaymentForm({account, relationID, price, onSent, attached, onBusy}: {
  account: FamilyBillingAccount;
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
  const validCount = Number.isInteger(count) && count >= 1 && count <= 1000;
  const [amount, setAmount] = useState("");
  const declared = amount.trim() === "" ? count * price : kopecks(amount);
  const [copied,setCopied]=useState(false);
  const [another,setAnother]=useState(false);
  if(account.pending_kopecks>0 && !another) return <button type="button" className="secondary" onClick={()=>setAnother(true)}>Это другой перевод</button>;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (sending.current || !validCount || !declared) return;
    const selected = attached ? null : new FormData(event.currentTarget).get("receipt");
    sending.current = true;
    setBusy(true);
    onBusy?.(true);
    setError(undefined);
    try {
      const original = attached ? await attached.load() : selected;
      const receipt = original instanceof File ? await shrinkReceipt(original) : original;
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
        request_id: requestID.current, declared_kopecks:declared, lessons: count, expected_price_kopecks: price, filename: receipt.name, receipt: btoa(raw)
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
          {[1, 2, 3, 4, 8, 16].map(size => <button key={size} type="button" className="secondary"
            aria-label={String(size)} aria-pressed={count === size} onClick={() => { if (lessons !== String(size)) requestID.current = null; setAmount(""); setLessons(String(size)); }}>
            <strong>{size}</strong><span>{money(size * price)}</span>
          </button>)}
          <button type="button" className="secondary" onClick={event => {
            requestID.current = null;
            setAmount("");
            setLessons("");
            event.currentTarget.form?.querySelector<HTMLInputElement>('[name=lessonCount]')?.focus();
          }}>Другое</button>
        </div>
      </fieldset>
      <label>Количество занятий<input name="lessonCount" type="number" min={1} max={1000} step={1} required value={lessons} disabled={busy}
        onChange={event => { requestID.current = null; setAmount("");setLessons(event.target.value); }}/></label>
      {validCount ? <p className={styles.total}><strong>К оплате {money(count * price)}</strong>Переведите сумму по СБП по реквизитам преподавателя и приложите чек.</p> : null}
      {validCount && !account.unpaid && <p>После подтверждения по тарифу · {account.balance+count} {lessonWord(account.balance+count)}</p>}
      {account.payment_instructions ? <div className="form-stack">
        <p style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{account.payment_instructions}</p>
        <button type="button" className="secondary" onClick={async()=>{try{await navigator.clipboard.writeText(account.payment_instructions);setCopied(true)}catch{setError(new Error("Выделите и скопируйте реквизиты вручную."))}}}>{copied?"Скопировано":"Скопировать реквизиты"}</button>
      </div>:<p>Перед переводом уточните реквизиты у преподавателя.</p>}
      <label>Переведено, ₽<input disabled={busy} inputMode="decimal" value={amount} placeholder={validCount?String(count*price/100):""}
         onChange={event=>{requestID.current=null;setAmount(event.target.value)}}/></label>
      {amount&&!declared?<p role="alert">Введите положительную сумму с точностью до копейки.</p>:null}
      {attached ? <p>Чек: <strong>{attached.name}</strong></p> :
        <label>Чек СБП (PNG или JPEG до 10 МБ, сжатие до 512 КБ)<input name="receipt" type="file" accept="image/png,image/jpeg" required disabled={busy}
          onChange={() => { requestID.current = null; }}/></label>}
      <button type="submit" disabled={busy || !validCount || !declared}>{busy ? "Отправляем…" : "Отправить чек на проверку"}</button>
    </form>
    {error ? <PaymentAccessError error={error} onConfirmed={() => setError(undefined)}/> : null}
  </>;
}

export function FamilyReceiptDialog({accountID, attached, scope, onClose, onSent}: {
  accountID: string;
  attached?: AttachedReceipt;
  scope?: { studentID: string; relationID?: string };
  onClose: () => void;
  onSent?: () => void;
}) {
  const [revision, setRevision] = useState(0);
  const [selectedStudent, setSelectedStudent] = useState("");
  const [selectedRelation, setSelectedRelation] = useState("");
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const refresh = () => setRevision(value => value + 1);
  const scopedStudent = scope?.studentID;
  const loadChildren = useCallback(async (signal: AbortSignal) => Array.from(await guardianChildren(accountID, signal)).filter(([id]) => !scopedStudent || id === scopedStudent), [accountID, scopedStudent]);
  const children = usePaymentData(loadChildren, revision);
  const studentID = children?.data?.find(([id]) => id === selectedStudent)?.[0] ??
    (children?.data?.length === 1 ? children.data[0][0] : "");
  const loadBilling = useCallback((signal: AbortSignal) => studentID ? familyApi.billing(studentID, signal) : Promise.resolve([]), [studentID]);
  const billing = usePaymentData(loadBilling, revision);
  const available = billing?.data?.filter(account => account.price_kopecks !== null && (!scope?.relationID || account.relation_id === scope.relationID));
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
        {account?.price_kopecks != null ? <PaymentForm account={account} key={account.relation_id} relationID={account.relation_id} price={account.price_kopecks}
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

  async function decide(payment: PendingFamilyPayment, input: Reconciliation) {
    const status=input.status;
    if (busy) return;
    const prompt = status === "confirmed" ? `Поступило ${money(input.received_kopecks)}. Зачислить ${input.credited_lessons} занятий, погасить ${input.settle_count}. Новый остаток — ${payment.balance+input.credited_lessons-input.settle_count}. Подтвердить?` : "Отклонить этот чек?";
    if (!window.confirm(prompt)) return;
    setBusy(true);
    setError(undefined);
    setMessage("");
    try {
      await familyApi.decidePayment(payment.id, input);
      setMessage(status === "confirmed" ? "Оплата подтверждена. Баланс обновлён." : "Чек отклонён.");
      setOffset(0);
      setSelected(undefined);
      refresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setMessage("Данные изменились или не совпадает цена прошлых уроков. Список обновлён. Проверьте сумму и остаток.");
        setSelected(undefined);
        refresh();
      } else {
        setError(err);
      }
    } finally {
      setBusy(false);
    }
  }

  return <><section className="family-section" id="payment-queue" tabIndex={-1} aria-labelledby="payment-queue-heading">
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
          <ReviewPayment key={selected.id} payment={selected} busy={busy || !receipt?.data} decide={input=>void decide(selected,input)}/>
        </section>
      </div>
    </EditorDialog>}
  </section>
  {result?.data && <RefundRequests revision={revision} refresh={refresh}/>}
  </>;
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
  return <><p>Занятий {payment.lessons} · {money(payment.lessons * payment.price_kopecks)}</p>{payment.declared_kopecks!=null&&payment.declared_kopecks!==payment.lessons*payment.price_kopecks&&<p>Заявлено {money(payment.declared_kopecks)}</p>}
    {payment.credited_lessons!=null&&<p>Подтверждено {money(payment.received_kopecks??0)} · {payment.credited_lessons} {lessonWord(payment.credited_lessons)}. Из них за прошедшие уроки — {payment.settle_count}.</p>}
    {payment.decision_reason&&<p>{payment.decision_reason}</p>}<time dateTime={payment.created_at}>{familyDate(payment.created_at)}</time></>;
}

function lessonWord(n:number) {
  const form=new Intl.PluralRules("ru").select(n);
  return form==="one"?"занятие":form==="few"?"занятия":"занятий";
}
function kopecks(text:string) {
  const m=/^(\d{1,11})(?:[,.](\d{1,2}))?$/.exec(text.trim());
  if(!m)return 0;
  const n=Number(m[1])*100+Number((m[2]??"").padEnd(2,"0"));
  return n<=1_000_000_000_000?n:0;
}
async function shrinkReceipt(file:File){
  if(!["image/jpeg","image/png"].includes(file.type)||file.size>10*1024*1024)throw new Error("Выберите скриншот PNG или JPEG до 10 МБ.");
  const img=await createImageBitmap(file);
  try{
    if(img.width*img.height<=4194304&&file.size<=512*1024)return file;
    const canvas=document.createElement("canvas");
    const scale=Math.min(1,2000/Math.max(img.width,img.height));
    canvas.width=Math.max(1,Math.round(img.width*scale));
    canvas.height=Math.max(1,Math.round(img.height*scale));
    const ctx=canvas.getContext("2d");
    if(!ctx)throw new Error("Не удалось обработать файл.");
    ctx.fillStyle="#fff";ctx.fillRect(0,0,canvas.width,canvas.height);ctx.drawImage(img,0,0,canvas.width,canvas.height);
    for(const quality of [.91,.84,.76,.68]){
      const blob=await new Promise<Blob|null>(resolve=>canvas.toBlob(resolve,"image/jpeg",quality));
      if(blob&&blob.size<=512*1024)return new File([blob],"receipt.jpg",{type:"image/jpeg"});
    }
    throw new Error("Обрежьте скриншот до нужной операции и повторите.");
  }finally{img.close()}
}

function AccountSettings({account,refresh}:{account:FamilyBillingAccount;refresh:()=>void}){
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState<unknown>();
  async function save(e:FormEvent<HTMLFormElement>){
    e.preventDefault();
    if(busy)return;
    const data=new FormData(e.currentTarget);
    if(!window.confirm("Обновить реквизиты и способ оплаты этого ученика?"))return;
    setBusy(true);
    try{
      await familyApi.setBillingSettings(account.relation_id,{billing_revision:account.billing_revision,
        payment_instructions:String(data.get("instruction")??"").trim(),self_payment:data.has("self")});
      refresh();
    }catch(error){setError(error)}finally{setBusy(false)}
  }
  return <details><summary>Реквизиты и самостоятельная оплата</summary>
    <form className="form-stack" onSubmit={save}>
      <label>Инструкция для перевода<textarea name="instruction" rows={3} maxLength={400} placeholder="Получатель, банк, номер телефона для СБП" defaultValue={account.payment_instructions}/></label>
      <label><input name="self" type="checkbox" defaultChecked={account.self_payment}/> Ученик может оплачивать сам</label>
      <small>Проверьте получателя. Реквизиты увидят подключённые плательщики этого ученика.</small>
      <button disabled={busy}>Сохранить настройки</button>
      {error?<PaymentAccessError error={error} retry={refresh}/>:null}
    </form>
  </details>;
}
function ReviewPayment({payment:p,busy,decide}:{payment:PendingFamilyPayment;busy:boolean;decide:(input:Reconciliation)=>void}){
  const [paid,setPaid]=useState("");
  const [count,setCount]=useState("");
  const [reason,setReason]=useState("");
  const [settle,setSettle]=useState("0");
  const amount=kopecks(paid),n=Number(count),cover=Number(settle);
  const difference=n!==p.lessons || amount!==n*p.price_kopecks || amount!==(p.declared_kopecks??p.lessons*p.price_kopecks);
  const valid=p.balance>=0&&Number.isInteger(n)&&n>=1&&n<=1000&&amount>=n&&(!difference||!!reason.trim())&&Number.isInteger(cover)&&cover>=0&&cover<=Math.min(n,p.unpaid)&&(!cover||(p.balance===0&&amount===n*p.price_kopecks));
  return <div className="form-stack">
    <p>Плательщик · {p.payer_name}</p>
    {p.balance < 0 && <p role="alert">У счёта отрицательный остаток. Перед зачислением нужна ручная сверка прошлых оплат и занятий.</p>}
    <label>Фактически поступило, ₽<input inputMode="decimal" value={paid} disabled={busy} onChange={e=>setPaid(e.target.value)}/></label>
    <label>Зачислить занятий<input type="number" min={1} max={1000} value={count} disabled={busy} onChange={e=>setCount(e.target.value)}/></label>
    {p.unpaid>0&&<label>В счёт прошлых уроков (ожидают оплаты · {p.unpaid})<input type="number" min={0} max={Math.min(n,p.unpaid)} disabled={busy} value={settle} onChange={e=>setSettle(e.target.value)}/></label>}
    {p.balance>=0 && amount>0 && n>0 && <p>По тарифу {money(n*p.price_kopecks)}. После зачисления останется {p.balance+n-cover} {lessonWord(p.balance+n-cover)}.</p>}
    {difference&&paid&&count&&<p>Проверьте расхождение. Вся указанная сумма будет распределена на пакет. Для частичного перевода сначала согласуйте условия.</p>}
    <label>Причина расхождения или отказа<input disabled={busy} maxLength={240} value={reason} onChange={e=>setReason(e.target.value)}/></label>
    <div className="actions">
      <button type="button" disabled={busy||!valid} onClick={()=>decide({status:"confirmed",expected_balance:p.balance,expected_unpaid:p.unpaid,received_kopecks:amount,credited_lessons:n,decision_reason:reason.trim(),settle_count:cover})}>Подтвердить оплату</button>
      <button type="button" className="secondary" disabled={busy||!reason.trim()} onClick={()=>decide({status:"rejected",received_kopecks:0,credited_lessons:0,decision_reason:reason.trim(),settle_count:0})}>Отклонить чек</button>
    </div>
  </div>;
}
