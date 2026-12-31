-- Only accounts with a configured payment method participate. Do not send
-- multiple requests when several lessons fall in the same 24-hour window.
with due as materialized (
  select distinct on (l.relation_id) l.id,l.student_id,l.organization_id,l.starts_at,
    l.learning_telegram_version as version,r.self_payment
  from lessons l join relations r on r.id=l.relation_id and r.organization_id=l.organization_id
    and r.student_id=l.student_id and r.tutor_id=l.tutor_id and r.status='active'
  where l.status='scheduled' and l.actual_started_at is null
    and l.starts_at>$1::timestamptz and l.starts_at<=$1::timestamptz+interval '24 hours'
    and r.payment_instructions<>'' and repet_needs_payment(l.id,$1)
  order by l.relation_id,l.starts_at,l.id
), events as (
  insert into learning_telegram_events(kind,entity_id,version,scheduled_for,vk_expanded_at)
    select 'payment_due',id,version,statement_timestamp(),statement_timestamp() from due
    on conflict do nothing returning entity_id
)
insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key)
select gen_random_uuid(),d.organization_id,p.id,'Проверьте оплату занятия',
  'До начала менее суток. По текущему балансу занятие не оплачено.',
  case when p.id=d.student_id then '/family#billing' else '/family/'||d.student_id::text||'?view=billing' end,
  'payment_due:'||d.id::text||':'||d.version::text
from due d join events on events.entity_id=d.id
cross join lateral (
  select d.student_id as id where d.self_payment
  union select g.guardian_id from guardian_links g where g.organization_id=d.organization_id
    and g.student_id=d.student_id and g.status='active'
) p
on conflict(user_id,idempotency_key) do nothing
