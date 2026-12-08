with active_lessons as not materialized (
  select l.*
  from lessons l join relations r
    on r.id = l.relation_id and r.organization_id = l.organization_id
    and r.student_id = l.student_id and r.tutor_id = l.tutor_id and r.status = 'active'
  where ($3::uuid is null or l.tutor_id = $3) and ($4::uuid is null or l.organization_id = $4)
), pending_homework as (
  select tutor_id, organization_id, count(*) as total
  from active_lessons where status = 'completed' and homework_due_at is not null and homework_sent_at is null
    and actual_finished_at <= $1
  group by tutor_id, organization_id
), first_today as (
  select distinct on (l.tutor_id) l.tutor_id, l.organization_id, l.starts_at, s.display_name
  from active_lessons l join users s on s.id = l.student_id and s.organization_id = l.organization_id
  where l.status <> 'cancelled'
    and l.starts_at >= $2::date::timestamp at time zone 'Europe/Moscow'
    and l.starts_at < ($2::date + 1)::timestamp at time zone 'Europe/Moscow'
  order by l.tutor_id, l.starts_at, l.id
), morning as (
  select coalesce(f.organization_id, h.organization_id) as organization_id,
    coalesce(f.tutor_id, h.tutor_id) as recipient,
    coalesce('Первое занятие в ' || to_char(f.starts_at at time zone 'Europe/Moscow', 'HH24:MI')
      || ' МСК · ' || f.display_name || '. ', '') ||
      case when h.total > 0 then 'Без отметки об отправке ДЗ: ' || h.total || '.' else 'Все отправки ДЗ отмечены.' end as body
  from first_today f full join pending_homework h using (organization_id, tutor_id)
  where ($1::timestamptz at time zone 'Europe/Moscow')::time between time '08:00' and time '11:59:59'
), lesson_events as (
  select l.organization_id, l.student_id as recipient, l.id, l.title as body, l.starts_at,
    'Скоро занятие' as title, 'before:' || l.id || ':' || extract(epoch from l.starts_at) as event_key
  from active_lessons l where l.status = 'scheduled' and l.actual_started_at is null
    and l.starts_at > $1 and l.starts_at <= $1::timestamptz + interval '1 hour'
  union all
  select organization_id, tutor_id, id, title, starts_at, 'Какую тему проходите?', 'topic:' || id
  from active_lessons where status = 'scheduled' and actual_finished_at is null and session_topic = ''
    and actual_started_at <= $1::timestamptz - interval '30 minutes'
  union all
  select organization_id, tutor_id, id, title, starts_at, 'Домашнее задание отправлено?',
    'homework:' || id || ':' || extract(epoch from homework_due_at)
  from active_lessons where status = 'completed' and homework_due_at <= $1 and homework_sent_at is null
), reminders as (
  select e.organization_id, e.recipient, e.title, e.body, e.event_key,
    '/calendar?view=day&date=' || to_char(e.starts_at at time zone u.timezone, 'YYYY-MM-DD') || '&lesson=' || e.id as href
  from lesson_events e join users u on u.id = e.recipient and u.organization_id = e.organization_id
  union all
  select organization_id, recipient, 'План на сегодня', body, 'morning:' || $2::date,
    '/calendar?view=day&date=' || $2::date from morning
  union all
  select l.organization_id, g.guardian_id, 'Занятие завершено', l.title, 'family-finished:' || l.id,
    '/family/' || l.student_id
  from active_lessons l join guardian_links g on g.organization_id = l.organization_id and g.student_id = l.student_id
  where l.status = 'completed' and l.actual_finished_at between $1::timestamptz - interval '1 day' and $1
    and g.status = 'active' and g.accepted_at <= l.actual_finished_at
)
