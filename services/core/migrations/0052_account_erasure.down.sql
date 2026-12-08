do $$
begin
    if exists(select 1 from account_erasures) then
        raise exception 'preserve confirmed account erasures before downgrading';
    end if;
end;
$$;

drop trigger sessions_active_account_guard on sessions;
drop function require_active_session_account();
drop trigger users_erased_account_guard on users;
drop function keep_erased_account_inactive();
alter table users drop constraint users_erased_identity, drop column erased_at;
drop table account_erasures;
