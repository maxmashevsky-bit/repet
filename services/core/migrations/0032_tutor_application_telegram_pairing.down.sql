drop index tutor_applications_telegram_waiting_idx;
alter table tutor_applications
    drop constraint tutor_applications_telegram_waiting_check,
    drop column telegram_waiting_for_chat;
drop table tutor_application_telegram_connections;
