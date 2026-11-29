create table tutor_applications (
    id uuid primary key default gen_random_uuid(),
    organization_id uuid not null references organizations(id) on delete cascade,
    recipient_email text not null check (recipient_email <> '' and recipient_email = lower(trim(recipient_email))),
    submission_key uuid,
    name text not null check (char_length(name) between 1 and 80),
    contact text not null check (char_length(contact) between 1 and 120),
    goal text not null check (goal in ('school', 'oge', 'ege', 'other')),
    grade text not null default '' check (char_length(grade) <= 40),
    note text not null default '' check (char_length(note) <= 500),
    status text not null default 'new' check (status in ('new', 'contacted', 'booked')),
    created_at timestamptz not null default now(),
    telegram_chat_id bigint check (telegram_chat_id > 0),
    telegram_attempts smallint not null default 0 check (telegram_attempts between 0 and 6),
    telegram_available_at timestamptz,
    unique (organization_id, recipient_email, submission_key),
    check (telegram_available_at is null or (telegram_chat_id is not null and telegram_attempts < 6))
);

create index tutor_applications_inbox_idx
    on tutor_applications (organization_id, recipient_email, created_at desc, id desc);
create index tutor_applications_new_idx
    on tutor_applications (organization_id, recipient_email) where status = 'new';
create index tutor_applications_telegram_idx
    on tutor_applications (organization_id, recipient_email, telegram_chat_id, telegram_available_at, id)
    where telegram_available_at is not null;
