revoke all on schema public from public,repet_runtime,repet_backup;
grant usage on schema public to repet_runtime,repet_backup;
grant select,insert,update,delete on all tables in schema public to repet_runtime;
grant usage,select on all sequences in schema public to repet_runtime;
grant select on all tables in schema public to repet_backup;
grant select on all sequences in schema public to repet_backup;

alter default privileges for role repet_migrate in schema public grant select,insert,update,delete on tables to repet_runtime;
alter default privileges for role repet_migrate in schema public grant usage,select on sequences to repet_runtime;
alter default privileges for role repet_migrate in schema public grant select on tables to repet_backup;
alter default privileges for role repet_migrate in schema public grant select on sequences to repet_backup;

select 'revoke insert,update,delete on table public.schema_migrations from repet_runtime'
where to_regclass('public.schema_migrations') is not null
\gexec

select 'revoke insert,update,delete on table public.guardian_chat_grants from repet_runtime'
where to_regclass('public.guardian_chat_grants') is not null
\gexec
select 'grant update(revoked_at) on table public.guardian_chat_grants to repet_runtime'
where to_regclass('public.guardian_chat_grants') is not null
\gexec
