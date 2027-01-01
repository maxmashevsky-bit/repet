alter table family_refund_requests
 add column resolution text,
 add column returned_kopecks bigint,
 add column resolved_at timestamptz,
 add column resolved_by uuid references users(id),
 add column resolution_reason text,
 add constraint family_refund_resolution_shape check (
   (resolution is null and returned_kopecks is null and resolved_at is null and resolved_by is null and resolution_reason is null)
   or (
     resolution is not null and resolution in ('returned','declined') and returned_kopecks is not null
     and resolved_at is not null and resolved_by is not null and resolution_reason is not null
     and char_length(resolution_reason) between 1 and 500
     and (resolution='returned' and returned_kopecks>0 or resolution='declined' and returned_kopecks=0)
   )
 );
