lock table chat_files, assignment_files, family_lesson_payments, pdf_imports, pdf_assets
    in share row exclusive mode;

-- Keep the owner on each assignment file so deleting an assignment by cascade
-- still releases usage after the parent row is gone.
alter table assignment_files add column owner_id uuid, add column organization_id uuid;
update assignment_files f set owner_id=case when f.purpose='condition' then a.tutor_id else a.student_id end,
    organization_id=a.organization_id
from assignments a where a.id=f.assignment_id;
alter table assignment_files alter column owner_id set not null, alter column organization_id set not null;

create table attachment_usage (
    organization_id uuid not null,
    owner_id uuid,
    files bigint not null check (files>=0),
    bytes bigint not null check (bytes>=0),
    starting_files bigint not null default 0,
    starting_bytes bigint not null default 0,
    unique nulls not distinct (organization_id,owner_id)
);

with existing as (
    select organization_id,owner_id,size_bytes as bytes from chat_files
    union all select organization_id,owner_id,size_bytes from assignment_files
    union all select r.organization_id,p.guardian_id,octet_length(p.receipt_image)
        from family_lesson_payments p join relations r on r.id=p.relation_id
    union all select organization_id,author_id,source_bytes from pdf_imports
    union all select p.organization_id,p.author_id,a.bytes from pdf_assets a join pdf_imports p on p.id=a.import_id
)
insert into attachment_usage(organization_id,owner_id,files,bytes)
select organization_id,owner_id,count(*),sum(bytes)::bigint from existing
group by grouping sets ((organization_id,owner_id),(organization_id));

create function check_attachment_quota() returns trigger language plpgsql as $$
begin
    -- Deferred checks see the final usage of the whole transaction, including
    -- replacements. Older accounts over a ceiling can reduce their usage.
    if exists (
        select 1 from attachment_usage u
        where u.organization_id=new.organization_id and u.owner_id is not distinct from new.owner_id
          and (u.files>greatest(u.starting_files,case when u.owner_id is null then 5000 else 500 end)
            or u.bytes>greatest(u.starting_bytes,case when u.owner_id is null then 2147483648 else 268435456 end))
    ) then
        raise exception 'attachment quota exceeded' using errcode='23514', constraint='attachment_quota_limit';
    end if;
    return null;
end $$;

create constraint trigger attachment_quota_limit after update on attachment_usage
    deferrable initially deferred for each row execute function check_attachment_quota();

create function change_attachment_usage(org uuid, owner uuid, file_delta bigint, byte_delta bigint)
returns void language plpgsql as $$
declare transaction_id xid := pg_current_xact_id()::xid;
begin
    if file_delta=0 and byte_delta=0 then
        return;
    end if;
    -- Lock the organization row first for every upload, followed by its owner.
    insert into attachment_usage(organization_id,owner_id,files,bytes)
        values(org,null,0,0) on conflict do nothing;
    update attachment_usage set
        starting_files=case when xmin=transaction_id then starting_files else files end,
        starting_bytes=case when xmin=transaction_id then starting_bytes else bytes end,
        files=files+file_delta,bytes=bytes+byte_delta
    where organization_id=org and owner_id is null;
    insert into attachment_usage(organization_id,owner_id,files,bytes)
        values(org,owner,0,0) on conflict do nothing;
    update attachment_usage set
        starting_files=case when xmin=transaction_id then starting_files else files end,
        starting_bytes=case when xmin=transaction_id then starting_bytes else bytes end,
        files=files+file_delta,bytes=bytes+byte_delta
    where organization_id=org and owner_id=owner;
end $$;

create function scope_assignment_file() returns trigger language plpgsql as $$
begin
    select a.organization_id,case when new.purpose='condition' then a.tutor_id else a.student_id end
        into strict new.organization_id,new.owner_id
        from assignments a where a.id=new.assignment_id;
    return new;
end $$;

create trigger scope_assignment_file before insert or update of assignment_id,purpose,organization_id,owner_id on assignment_files
    for each row execute function scope_assignment_file();

create function track_attachment_usage() returns trigger language plpgsql as $$
declare
    old_org uuid;
    old_owner uuid;
    old_bytes bigint;
    new_org uuid;
    new_owner uuid;
    new_bytes bigint;
begin
    if tg_op<>'INSERT' then
        case tg_table_name
            when 'chat_files', 'assignment_files' then
                old_org:=old.organization_id; old_owner:=old.owner_id; old_bytes:=old.size_bytes;
            when 'family_lesson_payments' then
                select organization_id into strict old_org from relations where id=old.relation_id;
                old_owner:=old.guardian_id; old_bytes:=octet_length(old.receipt_image);
            when 'pdf_imports' then
                old_org:=old.organization_id; old_owner:=old.author_id; old_bytes:=old.source_bytes;
            when 'pdf_assets' then
                select organization_id,author_id into strict old_org,old_owner from pdf_imports where id=old.import_id;
                old_bytes:=old.bytes;
        end case;
    end if;

    if tg_op<>'DELETE' then
        case tg_table_name
            when 'chat_files', 'assignment_files' then
                new_org:=new.organization_id; new_owner:=new.owner_id; new_bytes:=new.size_bytes;
            when 'family_lesson_payments' then
                select organization_id into strict new_org from relations where id=new.relation_id;
                new_owner:=new.guardian_id; new_bytes:=octet_length(new.receipt_image);
            when 'pdf_imports' then
                new_org:=new.organization_id; new_owner:=new.author_id; new_bytes:=new.source_bytes;
            when 'pdf_assets' then
                select organization_id,author_id into strict new_org,new_owner from pdf_imports where id=new.import_id;
                new_bytes:=new.bytes;
        end case;
    end if;

    if old_org=new_org and old_owner=new_owner then
        perform change_attachment_usage(new_org,new_owner,0,new_bytes-old_bytes);
    else
        if old_org is not null then
            perform change_attachment_usage(old_org,old_owner,-1,-old_bytes);
        end if;
        if new_org is not null then
            perform change_attachment_usage(new_org,new_owner,1,new_bytes);
        end if;
    end if;
    return null;
end $$;

create trigger chat_attachment_usage after insert or delete or update of organization_id,owner_id,size_bytes on chat_files
    for each row execute function track_attachment_usage();
-- A change to assignment_id or purpose may also change the derived owner.
create trigger assignment_attachment_usage after insert or delete or update on assignment_files
    for each row execute function track_attachment_usage();
create trigger receipt_attachment_usage after insert or delete or update of relation_id,guardian_id,receipt_image on family_lesson_payments
    for each row execute function track_attachment_usage();
create trigger pdf_source_attachment_usage after insert or delete or update of organization_id,author_id,source_bytes on pdf_imports
    for each row execute function track_attachment_usage();
create trigger pdf_asset_attachment_usage after insert or delete or update of import_id,bytes on pdf_assets
    for each row execute function track_attachment_usage();

-- The normal chat expiration and explicit cancellation remove metadata and
-- queue the exact object for removal in one transaction.
create table chat_file_removals (
    object_key text primary key check (object_key ~ '^[a-f0-9]{64}$'),
    retry_at timestamptz not null default clock_timestamp()
);
create index chat_file_removals_queue on chat_file_removals(retry_at,object_key);

-- Older originals keep their download behavior. New sources are available
-- only after processing by the isolated PDF worker.
alter table pdf_imports add column download_verified boolean not null default true;
alter table pdf_imports alter column download_verified set default false;
