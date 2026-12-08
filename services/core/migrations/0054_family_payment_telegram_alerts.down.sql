drop trigger family_payment_telegram_alert on family_lesson_payments;
drop function enqueue_family_payment_telegram_alert();

delete from learning_telegram_deliveries d using learning_telegram_events e
where d.event_id=e.id and e.kind='family_payment_requested';
delete from learning_telegram_events where kind='family_payment_requested';

alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
    'assignment_assigned', 'assignment_due', 'assignment_submitted', 'assignment_revision', 'assignment_graded',
    'lesson_reminder', 'lesson_rescheduled', 'lesson_cancelled'
));
