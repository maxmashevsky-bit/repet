import Link from "next/link";
import { formatTime } from "../../shared/lib/date";
import { Icon, type IconName } from "../ui/Icon";

export function DashboardMetric({ label, value, href, icon, accent = false }: {
  label: string;
  value: string | number;
  href: string;
  icon: IconName;
  accent?: boolean;
}) {
  return <Link className="panel dashboard-metric" href={href}>
    <span className="metric-label">{label}</span>
    <span className={`soft-icon${accent ? " terracotta-soft" : ""}`}><Icon name={icon} size={19} /></span>
    <strong>{value}</strong>
  </Link>;
}

export function NextLessonCard({ lesson, timezone, href, tutor }: {
  lesson?: { title: string; starts_at: string; ends_at: string };
  timezone: string;
  href: string;
  tutor?: string;
}) {
  const day = new Intl.DateTimeFormat("ru-RU", { day: "numeric", timeZone: timezone });
  const month = new Intl.DateTimeFormat("ru-RU", { month: "short", timeZone: timezone });
  const start = lesson && new Date(lesson.starts_at);

  return <article className="panel next-lesson-card">
    <header className="section-head">
      <h2>Ближайшее занятие</h2>
      <span className="soft-icon"><Icon name="calendar" size={19} /></span>
    </header>
    {lesson && start ? <div className="next-lesson-detail">
      <time dateTime={lesson.starts_at} className="lesson-date"><strong>{day.format(start)}</strong><span>{month.format(start)}</span></time>
      <div><strong>{lesson.title}</strong><p>{formatTime(lesson.starts_at, timezone)}–{formatTime(lesson.ends_at, timezone)}</p></div>
    </div> : <p className="empty">Запланированных занятий пока нет.</p>}
    <div className="next-lesson-footer">
      {tutor && <span>{tutor}</span>}
      <Link className="inline-link arrow-link" href={href}>Открыть календарь <Icon name="arrow" size={17} /></Link>
    </div>
  </article>;
}
