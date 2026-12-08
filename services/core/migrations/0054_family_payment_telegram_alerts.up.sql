alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
    'assignment_assigned', 'assignment_due', 'assignment_submitted', 'assignment_revision', 'assignment_graded',
    'lesson_reminder', 'lesson_rescheduled', 'lesson_cancelled', 'family_payment_requested'
));

create function enqueue_family_payment_telegram_alert() returns trigger language plpgsql as $$
begin
    insert into learning_telegram_events(kind, entity_id, version, scheduled_for, vk_expanded_at)
    values('family_payment_requested', new.id, 1, statement_timestamp(), statement_timestamp())
    on conflict do nothing;
    return new;
end $$;

create trigger family_payment_telegram_alert after insert on family_lesson_payments
for each row when (new.status='pending') execute function enqueue_family_payment_telegram_alert();
