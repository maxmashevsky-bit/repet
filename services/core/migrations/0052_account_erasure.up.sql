create table account_erasures (
    user_id uuid primary key,
    organization_id uuid not null,
    applied_at timestamptz not null,
    policy_version text not null check (policy_version ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$')
);

alter table users add column erased_at timestamptz,
    add constraint users_erased_identity check (erased_at is null or (
        email = 'erased.' || id::text || '@account.invalid'
        and display_name = 'Удалённый аккаунт' and password_hash is null and email_verified_at is null
    ));

create function keep_erased_account_inactive() returns trigger language plpgsql as $$
begin
    if (tg_op = 'UPDATE' and old.erased_at is not null and new.erased_at is distinct from old.erased_at)
       or (tg_op = 'INSERT' and new.erased_at is null and exists(select 1 from account_erasures e where e.user_id=new.id)) then
        raise exception 'erased account cannot be reactivated' using errcode='23514';
    end if;
    return new;
end;
$$;

create trigger users_erased_account_guard before insert or update of erased_at on users
for each row execute function keep_erased_account_inactive();

create function require_active_session_account() returns trigger language plpgsql as $$
begin
    perform 1 from users where id=new.user_id and organization_id=new.organization_id and erased_at is null for share;
    if not found then
        raise exception 'session requires an active account' using errcode='23514';
    end if;
    return new;
end;
$$;

create trigger sessions_active_account_guard before insert or update of user_id, organization_id on sessions
for each row execute function require_active_session_account();
