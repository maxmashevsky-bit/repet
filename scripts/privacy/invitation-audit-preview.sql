-- Scope is an explicitly selected organization. Run with psql -v ON_ERROR_STOP=1.
begin read only;
set local statement_timeout = '15s';

select coalesce((select max(version) from public.schema_migrations), '') as schema_version,
       count(*) filter (where action = 'invitation.created' and resource_type = 'invitation'
                         and jsonb_typeof(metadata) = 'object' and metadata ? 'student_email') as candidates,
       count(*) filter (where not (action = 'invitation.created' and resource_type = 'invitation'
                                   and jsonb_typeof(metadata) = 'object' and metadata ? 'student_email')) as skipped
from public.audit_events
where organization_id = :'organization'::uuid;

commit;
