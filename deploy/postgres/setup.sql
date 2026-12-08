\getenv runtime_password REPET_DB_RUNTIME_PASSWORD
\getenv migrate_password REPET_DB_MIGRATE_PASSWORD
\getenv backup_password REPET_DB_BACKUP_PASSWORD
\getenv restore_password REPET_DB_RESTORE_PASSWORD

-- Serialize setup against another operator or the migration job in this database.
select pg_advisory_xact_lock(82374101);
set local password_encryption='scram-sha-256';

select format('create role %I', name)
from unnest(array['repet_runtime','repet_migrate','repet_backup','repet_restore']) as name
where not exists(select from pg_roles where rolname=name)
\gexec

alter role repet_runtime login nosuperuser nocreatedb nocreaterole noinherit noreplication nobypassrls password :'runtime_password';
alter role repet_migrate login nosuperuser nocreatedb nocreaterole noinherit noreplication nobypassrls password :'migrate_password';
alter role repet_backup login nosuperuser nocreatedb nocreaterole noinherit noreplication nobypassrls password :'backup_password';
alter role repet_restore login nosuperuser createdb nocreaterole noinherit noreplication nobypassrls password :'restore_password';

do $$ begin
  if exists (
    select from pg_auth_members membership join pg_roles member on member.oid=membership.member
    join pg_roles granted on granted.oid=membership.roleid
    where member.rolname in ('repet_runtime','repet_migrate','repet_backup','repet_restore')
      and (member.rolname, granted.rolname) <> ('repet_restore','repet_migrate')
  ) then raise exception 'Unexpected Repet database role membership'; end if;
end $$;

grant repet_migrate to repet_restore with inherit false, set true, admin false;
select format('alter database %I owner to repet_restore',current_database()) \gexec
select format('revoke all on database %I from public,repet_runtime,repet_migrate,repet_backup',current_database()) \gexec
select format('grant connect on database %I to repet_runtime,repet_migrate,repet_backup',current_database()) \gexec
select format('grant create on database %I to repet_migrate',current_database()) \gexec

alter schema public owner to repet_migrate;

-- Adopt only objects in Repet's public schema that belonged to the old bootstrap user.
-- Extension members keep their extension ownership, and unrelated schemas remain untouched.
select format('alter %s %I.%I owner to repet_migrate',
              case object.relkind when 'S' then 'sequence' when 'v' then 'view'
                 when 'm' then 'materialized view' when 'f' then 'foreign table' else 'table' end,
              namespace.nspname,object.relname)
from pg_class object join pg_namespace namespace on namespace.oid=object.relnamespace
where namespace.nspname='public' and object.relowner=(select oid from pg_roles where rolname=current_user)
  and object.relkind in ('r','p','S','v','m','f')
  and not exists(select from pg_depend where classid='pg_class'::regclass and objid=object.oid and deptype in ('e','a','i'))
\gexec

select format('alter routine %I.%I(%s) owner to repet_migrate',namespace.nspname,object.proname,pg_get_function_identity_arguments(object.oid))
from pg_proc object join pg_namespace namespace on namespace.oid=object.pronamespace
where namespace.nspname='public' and object.proowner=(select oid from pg_roles where rolname=current_user)
  and not exists(select from pg_depend where classid='pg_proc'::regclass and objid=object.oid and deptype='e')
\gexec

\ir grants.sql
