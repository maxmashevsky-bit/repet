update tutor_applications set telegram_available_at = null where telegram_attempts >= 6;

alter table tutor_applications
    drop constraint tutor_applications_telegram_queue_check,
    drop column telegram_delivered_at,
    add constraint tutor_applications_check
        check (telegram_available_at is null or (telegram_chat_id is not null and telegram_attempts < 6));
