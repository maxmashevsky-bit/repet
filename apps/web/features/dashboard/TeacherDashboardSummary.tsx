"use client";

import Link from "next/link";
import { useState } from "react";
import type { CatalogPage } from "../../shared/api/catalog";
import { ApiError } from "../../shared/api/client";
import { familyApi, type PendingFamilyPayment } from "../../shared/api/family";
import type { Conversation } from "../../shared/api/types";
import { usePolling } from "../messages/usePolling";
import { Icon, type IconName } from "../ui/Icon";
import styles from "./TeacherDashboard.module.css";

const financeHref = "/family?view=payments#payment-queue";
const rubles = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB", maximumFractionDigits: 2, minimumFractionDigits: 0});

export function TeacherDashboardSummary({todayCount, reviewCount, studentCount, today, latestUnread}: {
  todayCount: number;
  reviewCount: number;
  studentCount: number;
  today: string;
  latestUnread?: Conversation;
}) {
  const [payments, setPayments] = useState<CatalogPage<PendingFamilyPayment>>();
  const [paymentError, setPaymentError] = useState<"locked" | "unavailable">();

  usePolling(async signal => {
    try {
      const result = await familyApi.pendingPayments(0, signal);
      if (!signal.aborted) {
        setPayments(result);
        setPaymentError(undefined);
      }
    } catch (error) {
      if (!signal.aborted) {
        setPayments(undefined);
        setPaymentError(error instanceof ApiError && error.code === "billing_reauthentication_required" ? "locked" : "unavailable");
      }
    }
  }, paymentError !== "locked", 15000);

  const stats: {label: string; value: number | string; href: string; icon: IconName; action: string}[] = [
    {label:"Занятия сегодня", value:todayCount, href:`/calendar?view=day&date=${today}`, icon:"calendar", action:"Открыть календарь"},
    {label:"ДЗ на проверке", value:reviewCount, href:"/tasks?status=submitted#review-assignments", icon:"task", action:"Открыть задания"},
    {label:"Чеки на проверке", value:payments?.total ?? "—", href:financeHref, icon:"attach", action:"Открыть финансы"},
    {label:"Ученики", value:studentCount, href:"/calendar/planner", icon:"user", action:"Открыть список"},
  ];

  return <>
    <div className={styles.stats}>
      {stats.map(({label, value, href, icon, action}) => <Link className={`panel ${styles.stat}`} key={href} href={href}>
        <span className={styles.statLabel}>{label}<span className="soft-icon"><Icon name={icon} size={19} /></span></span>
        <strong>{value}</strong><span>{action}</span>
      </Link>)}
    </div>
    <div className="dashboard-primary">
      <section className={`panel ${styles.workspaceSection}`} aria-labelledby="teacher-payment-summary">
        <div className={styles.sectionHeader}>
          <h2 id="teacher-payment-summary">Оплаты на проверке</h2>
          <Link className={styles.sectionLink} href={financeHref}>Все заявки <Icon name="chevron" size={16} /></Link>
        </div>
        {payments?.items.length ? <ul className={styles.rows}>
          {payments.items.slice(0, 3).map(payment => <li key={payment.id}>
            <Link className={styles.studentRow} href={financeHref}>
              <span className={styles.avatar} aria-hidden="true">{payment.student_name.slice(0, 1)}</span>
              <span className={styles.rowCopy}><strong>{payment.student_name}</strong><small>Занятий в пакете {payment.lessons}</small></span>
              <strong>{rubles.format((payment.declared_kopecks ?? payment.lessons * payment.price_kopecks) / 100)}</strong>
            </Link>
          </li>)}
        </ul> : <p className={styles.empty} role="status">{paymentError === "locked" ? "Подтвердите пароль в разделе оплаты, чтобы увидеть чеки." : paymentError ? "Список чеков недоступен." : payments ? "Нет оплат на проверке." : "Загружаем оплаты…"}</p>}
      </section>
      <section className={`panel ${styles.workspaceSection}`} aria-labelledby="teacher-messages-summary">
        <div className={styles.sectionHeader}>
          <h2 id="teacher-messages-summary">Новые сообщения</h2>
          <Link className={styles.sectionLink} href={latestUnread ? `/messages?conversation=${latestUnread.id}` : "/messages"} aria-label="Открыть сообщения"><Icon name="chat" size={19} /></Link>
        </div>
        {latestUnread ? <div className={styles.unread}>
          <Link className={styles.sectionLink} href={`/messages?conversation=${latestUnread.id}`}>{latestUnread.student_name}</Link>
          {latestUnread.last_message && <blockquote>{latestUnread.last_message}</blockquote>}
        </div> : <p className={styles.empty}>Непрочитанных сообщений нет.</p>}
      </section>
    </div>
  </>;
}
