create table auth_email_outbox (
    id uuid primary key default gen_random_uuid(),
    kind text not null check (kind in ('password_reset', 'verify_email')),
    email text not null,
    user_id uuid references users(id) on delete cascade,
    created_at timestamptz not null default clock_timestamp(),
    available_at timestamptz not null default clock_timestamp(),
    expires_at timestamptz not null default clock_timestamp() + interval '1 hour',
    issued_at timestamptz,
    attempts integer not null default 0 check (attempts >= 0),
    unique (kind, email),
    check ((kind = 'verify_email') = (user_id is not null))
);

create index auth_email_outbox_ready_idx on auth_email_outbox(kind, available_at);
