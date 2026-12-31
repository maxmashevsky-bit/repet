with upcoming as materialized (
    select a.id,a.organization_id,a.student_id,a.due_at,a.learning_telegram_version,
      case when a.due_at <= $1 then 'assignment_overdue' else 'assignment_due' end as kind
    from assignments a
    where a.kind='file' and a.status in ('assigned','revision')
      and a.due_at between $1::timestamptz-interval '1 day' and $1::timestamptz+interval '1 day'
      and exists(select from relations r where r.organization_id=a.organization_id and r.student_id=a.student_id
        and r.tutor_id=a.tutor_id and r.status='active')
), overdue_events as (
    insert into learning_telegram_events(kind,entity_id,version,scheduled_for)
    select kind,id,learning_telegram_version,$1 from upcoming where kind='assignment_overdue'
    on conflict(kind,entity_id,version) do nothing
), recipients as (
    select u.*,u.student_id as recipient,'/tasks/'||u.id as href from upcoming u
    union all
    select u.*,g.guardian_id,'/family/'||u.student_id||'?view=assignments&assignment='||u.id
    from upcoming u join guardian_links g
    on g.organization_id=u.organization_id and g.student_id=u.student_id and g.status='active'
)
insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key)
select gen_random_uuid(),organization_id,recipient,
  case when kind='assignment_overdue' then 'Срок сдачи задания прошёл' else 'Скоро срок сдачи задания' end,
  '',href,kind||':'||id||':'||learning_telegram_version
from recipients
on conflict(user_id,idempotency_key) do nothing;
