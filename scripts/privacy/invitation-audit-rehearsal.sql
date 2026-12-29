-- Candidate policy for synthetic data until approved. Revalidate each batch count.
begin;
set local lock_timeout = '1s';
set local statement_timeout = '15s';

with batch as materialized (
    select id
    from public.audit_events
    where organization_id = :'organization'::uuid
      and action = 'invitation.created' and resource_type = 'invitation'
      and jsonb_typeof(metadata) = 'object' and metadata ? 'student_email'
    order by id limit 500 for update
), checked as (
    select count(*) as found from batch
), changed as (
    update public.audit_events e set metadata = e.metadata - 'student_email'
    from batch, checked
    where e.id = batch.id and checked.found = :'expected_batch'::integer
    returning 1
)
select found as candidates, (select count(*) from changed) as changed,
       found = :'expected_batch'::integer as matched
from checked;

commit;
