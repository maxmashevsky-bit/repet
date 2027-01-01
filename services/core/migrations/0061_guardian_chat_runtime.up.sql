-- Product sessions may read and revoke separately issued grants. They cannot issue them.
do $$ begin
 if exists (select 1 from pg_roles where rolname='repet_runtime') then
  revoke insert,update,delete on table guardian_chat_grants from repet_runtime;
  grant update(revoked_at) on table guardian_chat_grants to repet_runtime;
 end if;
end $$;
