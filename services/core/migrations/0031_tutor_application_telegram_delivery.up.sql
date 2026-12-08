alter table tutor_applications
    add column telegram_delivered_at timestamptz,
    drop constraint tutor_applications_check,
    add constraint tutor_applications_telegram_queue_check
        check (telegram_available_at is null or (telegram_chat_id is not null and telegram_delivered_at is null));
