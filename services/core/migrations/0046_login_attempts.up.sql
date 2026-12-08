create table auth_login_attempts (
    subject_hash text primary key check (length(subject_hash) = 64),
    failures integer not null default 0 check (failures >= 0),
    lease_id uuid,
    available_at timestamptz not null,
    expires_at timestamptz not null
);

create index auth_login_attempts_expiry_idx on auth_login_attempts(expires_at);
