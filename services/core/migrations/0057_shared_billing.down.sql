-- Downgrade only before accepting any new financial records.
do $$ begin
 if exists(select from telegram_receipt_drafts where lessons>50)
 or exists(select from learning_telegram_events where kind in ('lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due'))
 or exists(select from lesson_billing_entries) or exists(select from family_lesson_payments where decided_by is not null or declared_kopecks is not null or lessons>50)
 or exists(select from relations where billing_revision>0) or exists(select from assignments where source_lesson_id is not null)
 or exists(select from lessons where homework_skipped)
 then raise exception 'Billing data exists. Restore the verified pre-upgrade backup instead of deleting records.'; end if;
end $$;
drop function repet_needs_payment(uuid,timestamptz);
drop function repet_balance(uuid);
drop table lesson_billing_entries;
drop index payment_fifo;
alter table assignments drop column source_lesson_id;
alter table lessons drop column homework_skipped;
alter table relations drop column self_payment,drop column payment_instructions,drop column billing_revision;
alter table family_lesson_payments drop constraint family_lesson_payments_lessons_check,
 add constraint family_lesson_payments_lessons_check check(lessons between 1 and 50),
 drop constraint payment_settlement_valid,drop column declared_kopecks,drop column received_kopecks,
 drop column credited_lessons,drop column decision_reason,drop column decided_by,drop column settle_count;
alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check(kind in (
 'assignment_assigned','assignment_due','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested'));
alter table telegram_receipt_drafts drop constraint telegram_receipt_drafts_lessons_check,
 add constraint telegram_receipt_drafts_lessons_check check(lessons between 1 and 50);
