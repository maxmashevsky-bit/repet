-- Downgrading with issued work would remove its submission history. Require an empty feature first.
do $$
begin
    if exists (select from homework_templates) then
        raise exception 'File homework exists. Preserve its data before downgrading.';
    end if;
end $$;
drop index messages_homework_event;
alter table messages drop column homework_attempt;
drop table homework_attempts,file_homework,homework_versions,homework_files,homework_templates;
alter table assignments drop constraint assignments_kind_check;
alter table assignments add constraint assignments_kind_check check (kind in ('text','material'));
drop index assignments_file_due;
delete from learning_telegram_deliveries where event_id in (select id from learning_telegram_events where kind='assignment_overdue');
delete from learning_vk_deliveries where event_id in (select id from learning_telegram_events where kind='assignment_overdue');
delete from learning_telegram_events where kind='assignment_overdue';
alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
 'assignment_assigned','assignment_due','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested',
 'lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due'
));
