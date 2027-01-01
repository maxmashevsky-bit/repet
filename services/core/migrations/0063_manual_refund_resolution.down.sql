do $$ begin
 if exists (select 1 from family_refund_requests where resolution is not null) then
  raise exception 'Keep schema 0063 to preserve recorded refunds';
 end if;
end $$;

alter table family_refund_requests
 drop constraint family_refund_resolution_shape,
 drop column resolution,
 drop column returned_kopecks,
 drop column resolved_at,
 drop column resolved_by,
 drop column resolution_reason;
