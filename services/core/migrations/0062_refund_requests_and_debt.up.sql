create table family_refund_requests (
 payment_id uuid primary key references family_lesson_payments(id),
 requested_by uuid not null references users(id),
 created_at timestamptz not null default clock_timestamp()
);
create index family_refund_recent on family_refund_requests(created_at desc,payment_id);

alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
 'assignment_assigned','assignment_due','assignment_overdue','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested',
 'lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due','lesson_debt_reminder'
));

-- Guard mixed-version and concurrent writes without editing historical debt rows.
create function prevent_second_unpaid_lesson() returns trigger language plpgsql as $$ begin
 perform pg_advisory_xact_lock(hashtextextended(new.relation_id::text||':billing',0));
 if exists(select from repet_balance(new.relation_id) b where b.unpaid>0 or b.used>b.credited) then
  raise exception 'second unpaid lesson' using errcode='23514',constraint='lesson_debt_limit';
 end if;
 return new;
end $$;
create trigger lesson_debt_limit before insert on lesson_billing_entries
 for each row when (new.kind='awaiting') execute function prevent_second_unpaid_lesson();
