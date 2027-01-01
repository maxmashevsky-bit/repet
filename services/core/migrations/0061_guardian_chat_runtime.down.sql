do $$ begin
 if exists (select 1 from pg_roles where rolname='repet_runtime') then
  grant insert,update,delete on table guardian_chat_grants to repet_runtime;
 end if;
end $$;
