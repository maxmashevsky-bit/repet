"use client";

import Link from "next/link";
import { useEffect, useState, type ReactNode } from "react";
import { familyApi, type FamilyReport } from "../../shared/api/family";
import { useWorkspace } from "../app-shell/AppShell";
import { FamilyError } from "../family/FamilyUI";
import { guardianChildren } from "../family/guardian-access";
import { familyRange, parseFamilyReport } from "../family/model";
import { Icon } from "../ui/Icon";
import { DashboardMetric, NextLessonCard } from "./DashboardCards";

export function FamilyDashboardEntry({ children }: { children: ReactNode }) {
  const { dashboard } = useWorkspace();
  const { id } = dashboard.user;
  const studies = dashboard.relations.some(relation => relation.student_id === id && relation.status === "active");
  const [links, setLinks] = useState<Map<string, string>>();

  useEffect(() => {
    if (studies) return;
    const controller = new AbortController();
    guardianChildren(id, controller.signal).then(children => {
      if (!controller.signal.aborted) setLinks(children);
    }).catch(() => {
      if (!controller.signal.aborted) setLinks(new Map());
    });
    return () => controller.abort();
  }, [id, studies]);

  if (studies) return children;
  if (!links) return <p role="status">Загружаем кабинет…</p>;
  return links.size ? <ParentDashboard links={links} /> : children;
}

function ParentDashboard({ links }: { links: Map<string, string> }) {
  const { dashboard: { user } } = useWorkspace();
  const [[firstID, firstName]] = links;
  const [selected, setSelected] = useState(firstID);
  const childName = links.get(selected) ?? firstName;
  const childPath = `/family/${selected}`;
  const [result, setResult] = useState<{ studentID: string; report?: FamilyReport; error?: unknown }>();
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    familyApi.report(selected, familyRange(), controller.signal).then(parseFamilyReport).then(report => {
      if (report.student.id !== selected) throw new Error("Некорректный кабинет ребёнка.");
      if (!controller.signal.aborted) setResult({ studentID: selected, report });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setResult({ studentID: selected, error });
    });
    return () => controller.abort();
  }, [selected, revision]);

  const current = result?.studentID === selected ? result : undefined;
  const report = current?.report;
  const nextLesson = report?.lessons.items.filter(lesson => lesson.status === "scheduled" && Date.parse(lesson.ends_at) > Date.parse(report.generated_at))
    .sort((first, second) => first.starts_at.localeCompare(second.starts_at))[0];
  const latestNote = report?.notes.items[0];
  const attention = report?.assignments.items.find(assignment => assignment.status === "revision" || assignment.status === "overdue");
  const exam = report?.exams.items[0];

  return <section className="dashboard-page parent-dashboard">
    <header className="dashboard-parent-heading">
      <div><p className="eyebrow">Кабинет родителя</p><h1>Здравствуйте, {user.display_name}!</h1></div>
      {links.size > 1 ? <label>Ребёнок<select value={selected} onChange={event => setSelected(event.target.value)}>
        {Array.from(links, ([id, name]) => <option key={id} value={id}>{name}</option>)}
      </select></label> : <Link className="panel child-selector" href="/family"><span className="avatar" aria-hidden="true">{childName.slice(0, 1)}</span>{childName}<Icon name="chevron" size={16} /></Link>}
    </header>
    <div className="dashboard-primary">
      <article className="hero-card dashboard-hero">
        <div className="hero-content">
          <p className="hero-kicker"><Icon name="chart" size={17} /> Прогресс ученика</p>
          <h2>Учёба · {childName}</h2>
          <div className="actions hero-actions">
            <Link href={childPath} className="button hero-primary">Посмотреть отчёт</Link>
            <Link href={`${childPath}?view=assignments`} className="button hero-secondary">Открыть задания</Link>
          </div>
        </div>
      </article>
      {report ? <NextLessonCard lesson={nextLesson} timezone={user.timezone} href={`${childPath}?view=lessons`} tutor={nextLesson?.tutor_name} /> :
        <article className="panel next-lesson-card">{current?.error ? <FamilyError error={current.error} retry={() => setRevision(value => value + 1)} /> : <p role="status">Загружаем ближайшее занятие…</p>}</article>}
    </div>
    {report && <>
      <div className="dashboard-metrics">
        <DashboardMetric label="Занятия за период" value={report.lessons.total} href={`${childPath}?view=lessons`} icon="calendar" />
        <DashboardMetric label="Домашние задания" value={report.assignments.total} href={`${childPath}?view=assignments`} icon="task" />
        <DashboardMetric label="Оплата занятий" value="Баланс" href={`${childPath}?view=billing`} icon="book" accent />
        <DashboardMetric label="Последний пробник" value={exam ? `${exam.points} / ${exam.max_points}` : "—"} href={`${childPath}?view=exams`} icon="chart" />
      </div>
      <div className="dashboard-cards parent-dashboard-cards">
        <article className="panel summary-card">
          <div className="summary-heading"><span className="soft-icon terracotta-soft"><Icon name="task" size={19} /></span><h2>Требует внимания</h2></div>
          {attention ? <strong>{attention.title}</strong> : <p className="empty">Среди последних заданий нет просроченных или отправленных на доработку.</p>}
          <Link className="inline-link arrow-link" href={`${childPath}?view=assignments`}>Домашние задания <Icon name="arrow" size={17} /></Link>
        </article>
        <article className="panel summary-card">
          <div className="summary-heading"><span className="soft-icon"><Icon name="chat" size={19} /></span><h2>Последний комментарий</h2></div>
          {latestNote ? <><strong>{latestNote.tutor_name}</strong><p className="dashboard-note">{latestNote.body}</p></> : <p className="empty">Преподаватель пока не оставил комментарий.</p>}
          <Link className="inline-link arrow-link" href={`${childPath}?view=notes`}>Все комментарии <Icon name="arrow" size={17} /></Link>
        </article>
      </div>
    </>}
  </section>;
}
