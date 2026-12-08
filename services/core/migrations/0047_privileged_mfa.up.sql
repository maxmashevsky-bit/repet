alter table sessions add column mfa_verified_at timestamptz;

create table account_totp (
    user_id uuid primary key references users(id) on delete cascade,
    encrypted_secret bytea not null,
    setup_session_id uuid references sessions(id) on delete cascade,
    setup_expires_at timestamptz,
    enabled_at timestamptz,
    last_counter bigint not null default -1,
    check ((enabled_at is null) = (setup_session_id is not null)),
    check ((enabled_at is null) = (setup_expires_at is not null))
);

create table account_mfa_recovery_codes (
    user_id uuid not null references account_totp(user_id) on delete cascade,
    code_hash text not null check (length(code_hash) = 64),
    used_at timestamptz,
    primary key (user_id, code_hash)
);

create function revoke_sessions_on_role_change() returns trigger language plpgsql as $$
begin
    update sessions set revoked_at = clock_timestamp()
    where user_id = new.id and revoked_at is null;
    return new;
end;
$$;

create trigger revoke_sessions_on_role_change after update of role on users
for each row when (old.role is distinct from new.role)
execute function revoke_sessions_on_role_change();
