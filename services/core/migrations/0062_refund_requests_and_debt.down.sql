drop trigger lesson_debt_limit on lesson_billing_entries;
drop function prevent_second_unpaid_lesson();
do $$ begin
 if exists(select from family_refund_requests) or exists(select from learning_telegram_events where kind='lesson_debt_reminder') then
  raise exception 'refund requests and debt reminder history require a forward migration';
 end if;
end $$;
drop table family_refund_requests;
alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
 'assignment_assigned','assignment_due','assignment_overdue','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested',
 'lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due'
));
