-- A pending tutor proposal cannot become an ordinary child-issued invitation on rollback.
update guardian_links set status='revoked',revoked_at=clock_timestamp()
 where requested_by_relation_id is not null and status='pending' and student_confirmed_at is null;
alter table guardian_links drop column student_confirmed_at, drop column requested_by_relation_id;
