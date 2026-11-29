create table tutor_application_telegram_connections (
    organization_id uuid not null references organizations(id) on delete cascade,
    recipient_email text not null,
    chat_id bigint not null check (chat_id > 0),
    connected_at timestamptz not null default now(),
    primary key (organization_id, recipient_email)
);

alter table tutor_applications
    add column telegram_waiting_for_chat boolean not null default false,
    add constraint tutor_applications_telegram_waiting_check check (
        not telegram_waiting_for_chat or (
            telegram_chat_id is null and telegram_available_at is null and telegram_delivered_at is null
        )
    );

create index tutor_applications_telegram_waiting_idx
    on tutor_applications (organization_id, recipient_email, created_at, id)
    where telegram_waiting_for_chat;
