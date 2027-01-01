-- Notify once on day 1 and every third day while the oldest unpaid lesson remains.
-- Pending transfers get reviewed without another payment nudge.
with debts as materialized (
    select distinct on (e.relation_id) e.lesson_id,e.relation_id,r.student_id,r.organization_id,
        floor(extract(epoch from ($1::timestamptz-e.recorded_at))/86400)::int as age
    from lesson_billing_entries e join relations r on r.id=e.relation_id and r.status='active'
    join lessons l on l.id=e.lesson_id and l.status='completed' and l.relation_id=r.id
    where e.kind='awaiting'
      and not exists(select 1 from family_lesson_payments p where p.relation_id=r.id and p.status='pending')
    order by e.relation_id,e.recorded_at,e.lesson_id
), due as materialized (
    select * from debts where age=1 or (age>=3 and age%3=0)
), events as (
    insert into learning_telegram_events(kind,entity_id,version,scheduled_for,vk_expanded_at)
    select 'lesson_debt_reminder',lesson_id,age,statement_timestamp(),statement_timestamp() from due
    on conflict do nothing returning entity_id
)
insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key)
select gen_random_uuid(),d.organization_id,p.id,'Проверьте оплату занятия',
    'Проведённое занятие ожидает оплаты. Подробности в личном кабинете.',
    case when p.id=d.student_id then '/family#billing' else '/family/'||d.student_id::text||'?view=billing' end,
    'debt_reminder:'||d.lesson_id::text||':'||d.age::text
from due d join events on events.entity_id=d.lesson_id
cross join lateral (
    select d.student_id as id
    union select g.guardian_id from guardian_links g
    where g.organization_id=d.organization_id and g.student_id=d.student_id and g.status='active'
) p
join users u on u.id=p.id and u.erased_at is null
on conflict(user_id,idempotency_key) do nothing;
