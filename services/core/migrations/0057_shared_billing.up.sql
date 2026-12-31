alter table telegram_receipt_drafts drop constraint telegram_receipt_drafts_lessons_check,
 add constraint telegram_receipt_drafts_lessons_check check(lessons between 1 and 1000);
-- guardian_id remains the payer's users.id for compatibility with the receipt inbox.
-- Keep original quote, image and idempotency key even if reconciliation differs.
alter table family_lesson_payments
 drop constraint family_lesson_payments_lessons_check,
 add constraint family_lesson_payments_lessons_check check (lessons between 1 and 1000),
 add column declared_kopecks bigint check (declared_kopecks between 1 and 1000000000000),
 add column received_kopecks bigint check (received_kopecks between 1 and 1000000000000),
 add column credited_lessons integer check (credited_lessons between 1 and 1000),
 add column decision_reason text not null default '' check (char_length(decision_reason)<=240),
 add column decided_by uuid references users(id),
 add column settle_count integer not null default 0,
 add constraint payment_settlement_valid check (
   (received_kopecks is null and credited_lessons is null and settle_count=0)
   or (status='confirmed' and credited_lessons is not null and received_kopecks is not null
       and received_kopecks>=credited_lessons and settle_count between 0 and credited_lessons));
alter table relations add column self_payment boolean not null default false,
 add column payment_instructions text not null default '' check(char_length(payment_instructions)<=400),
 add column billing_revision integer not null default 0;
alter table lessons add column homework_skipped boolean not null default false;
alter table assignments add column source_lesson_id uuid references lessons(id);
create unique index assignments_once_per_lesson on assignments(source_lesson_id) where source_lesson_id is not null;

create table lesson_billing_entries (
 lesson_id uuid primary key references lessons(id),
 relation_id uuid not null references relations(id),
 kind text not null check (kind in ('paid','awaiting','free')),
 amount_kopecks bigint not null check (amount_kopecks>=0),
 actor_id uuid not null references users(id),
 recorded_at timestamptz not null default clock_timestamp(),
 settled_by uuid references family_lesson_payments(id),
 check (kind='paid' or settled_by is null),
 check ((kind='free' and amount_kopecks=0) or (kind<>'free' and amount_kopecks>0))
);
create index lesson_entries_account on lesson_billing_entries(relation_id,kind,recorded_at,lesson_id);
create index payment_fifo on family_lesson_payments(relation_id,decided_at,id) where status='confirmed';

-- Newly finished lessons always have an explicit entry. Preserve the legacy boundary
-- for pre-migration history only, without turning prior trial lessons into debt.
create function repet_balance(account uuid) returns table(
 credited bigint, used bigint, first_payment timestamptz, remaining bigint,
 next_price bigint, unpaid bigint, pending bigint, debt bigint
) language sql stable as $$
 with packages as (
   select id,decided_at,coalesce(credited_lessons,lessons)::bigint n,
          coalesce(received_kopecks,lessons*price_kopecks) amount
   from family_lesson_payments where relation_id=account and status='confirmed'
 ), totals as (
   select coalesce(sum(n),0)::bigint credits,min(decided_at) first_at from packages
 ), consumption as (
   select credits,first_at,
     (select count(*) from lessons l join relations r on r.id=l.relation_id
      where l.relation_id=account and l.status='completed' and l.tutor_id=r.tutor_id
      and l.student_id=r.student_id and l.organization_id=r.organization_id
      and coalesce(l.actual_finished_at,l.ends_at)>=first_at
      and not exists(select 1 from lesson_billing_entries e where e.lesson_id=l.id))
     + (select count(*) from lesson_billing_entries where relation_id=account and kind='paid') as debits
   from totals
 ), lots as (
   select n,amount,decided_at,id,
     least(n,greatest(0,debits+n-sum(n) over(order by decided_at,id)))::bigint consumed
   from packages cross join consumption
 )
 select credits,debits,first_at,
   coalesce((select sum(amount-(amount/n)*consumed-least(amount%n,consumed)) from lots),0)::bigint,
   coalesce((select amount/n+(consumed<amount%n)::integer from lots where consumed<n order by decided_at,id limit 1),0)::bigint,
   (select count(*) from lesson_billing_entries where relation_id=account and kind='awaiting'),
   (select coalesce(sum(coalesce(declared_kopecks,lessons*price_kopecks)),0)::bigint from family_lesson_payments where relation_id=account and status='pending'),
   (select coalesce(sum(amount_kopecks),0)::bigint from lesson_billing_entries where relation_id=account and kind='awaiting')
 from consumption
$$;

alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
 'assignment_assigned','assignment_due','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested',
 'lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due'
));

create function repet_needs_payment(lesson uuid, instant timestamptz) returns boolean language sql stable as $$
 select exists(
   select from lessons l join relations r on r.id=l.relation_id
   cross join lateral repet_balance(l.relation_id) b
   where l.id=lesson and l.status='scheduled' and l.actual_started_at is null
   and r.status='active' and r.payment_instructions<>'' and b.pending=0
   and l.starts_at>instant and l.starts_at<=instant+interval '24 hours'
   and exists(select from tutor_plans p cross join lateral jsonb_array_elements(p.document->'students') a
     where p.tutor_id=r.tutor_id and p.organization_id=r.organization_id and a->>'relation_id'=r.id::text and (a->>'price_kopecks')::bigint>0)
   and b.credited-b.used <= (select count(*) from lessons x where x.relation_id=l.relation_id
     and x.status='scheduled' and (x.starts_at,x.id)<(l.starts_at,l.id)
     and (x.starts_at>instant or x.actual_started_at is not null)))
$$;
