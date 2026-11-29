alter table guardian_links
 add column requested_by_relation_id uuid references relations(id),
 add column student_confirmed_at timestamptz,
 add constraint guardian_request_consent check (
   requested_by_relation_id is null and student_confirmed_at is null
   or requested_by_relation_id is not null and (status <> 'active' or student_confirmed_at is not null)
 );
create index guardian_requested_by on guardian_links(requested_by_relation_id) where requested_by_relation_id is not null;
