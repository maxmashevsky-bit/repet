-- Family access by itself does not authorize chat. Grants are per relation and link.
create table guardian_chat_grants (
 id uuid primary key default gen_random_uuid(),
 relation_id uuid not null references relations(id),
 guardian_link_id uuid not null references guardian_links(id),
 guardian_id uuid not null references users(id),
 created_at timestamptz not null default clock_timestamp(),
 revoked_at timestamptz
);
create unique index guardian_chat_live_pair on guardian_chat_grants(relation_id,guardian_id) where revoked_at is null;
create index guardian_chat_by_link on guardian_chat_grants(guardian_link_id) where revoked_at is null;

create function validate_guardian_chat_grant() returns trigger language plpgsql as $$ begin
 if tg_op='UPDATE' then
  if (new.id,new.relation_id,new.guardian_link_id,new.guardian_id,new.created_at)
        is distinct from (old.id,old.relation_id,old.guardian_link_id,old.guardian_id,old.created_at)
     or (old.revoked_at is not null and new.revoked_at is distinct from old.revoked_at) then
   raise exception 'immutable guardian chat grant' using errcode='23514';
  end if;
 elsif not exists (
  select 1 from relations r join guardian_links g on g.id=new.guardian_link_id
  join users u on u.id=g.guardian_id and u.organization_id=r.organization_id and u.erased_at is null
  where r.id=new.relation_id and r.status='active' and g.status='active' and g.student_confirmed_at is not null
    and g.organization_id=r.organization_id and g.student_id=r.student_id
    and g.requested_by_relation_id=r.id and g.guardian_id=new.guardian_id and r.tutor_id<>g.guardian_id
 ) then
  raise exception 'guardian chat consent required' using errcode='23514';
 end if;
 return new;
end $$;
create trigger guardian_chat_grant_scope before insert or update on guardian_chat_grants
 for each row execute function validate_guardian_chat_grant();

create function revoke_guardian_chat_grants() returns trigger language plpgsql as $$ begin
 if tg_table_name='relations' then
  update guardian_chat_grants set revoked_at=clock_timestamp() where relation_id=new.id and revoked_at is null;
 else
  update guardian_chat_grants set revoked_at=clock_timestamp() where guardian_link_id=new.id and revoked_at is null;
 end if;
 return new;
end $$;
create trigger guardian_chat_end_relation after update of status on relations for each row
 when (old.status='active' and new.status<>'active') execute function revoke_guardian_chat_grants();
create trigger guardian_chat_end_link after update of status on guardian_links for each row
 when (old.status='active' and new.status<>'active') execute function revoke_guardian_chat_grants();

-- Keep the legacy unique key valid for both old and new binaries.
-- A guardian chat's child is identified by its relation, outside the participant field.
alter table conversations add column guardian_chat_grant_id uuid unique references guardian_chat_grants(id);
alter table conversations add column guardian_id uuid references users(id);
alter table conversations alter column student_id drop not null;
alter table conversations add constraint conversation_guardian_shape check (
 (guardian_chat_grant_id is null and guardian_id is null and student_id is not null) or
 (guardian_chat_grant_id is not null and guardian_id is not null and relation_id is not null and student_id is null and guardian_id<>tutor_id)
);
create index conversations_guardian_inbox on conversations(organization_id,guardian_id) where guardian_id is not null;

create function validate_guardian_conversation() returns trigger language plpgsql as $$ begin
 if tg_op='UPDATE' and (old.guardian_chat_grant_id is not null or new.guardian_chat_grant_id is not null)
   and (new.id,new.organization_id,new.relation_id,new.tutor_id,new.student_id,new.guardian_chat_grant_id,new.guardian_id)
       is distinct from (old.id,old.organization_id,old.relation_id,old.tutor_id,old.student_id,old.guardian_chat_grant_id,old.guardian_id) then
  raise exception 'immutable guardian conversation' using errcode='23514';
 end if;
 if tg_op='INSERT' and new.guardian_chat_grant_id is not null and not exists(
  select 1 from guardian_chat_grants grant_row join relations r on r.id=grant_row.relation_id
  join guardian_links g on g.id=grant_row.guardian_link_id
  where grant_row.id=new.guardian_chat_grant_id and grant_row.revoked_at is null
   and r.id=new.relation_id and r.status='active' and r.organization_id=new.organization_id
   and r.tutor_id=new.tutor_id and g.status='active'
   and g.guardian_id=new.guardian_id and grant_row.guardian_id=new.guardian_id
 ) then raise exception 'guardian chat relation required' using errcode='23514';
 end if;
 return new;
end $$;
create trigger guardian_conversation_scope before insert or update on conversations for each row execute function validate_guardian_conversation();

create function active_guardian_chat(grant_id uuid, relation uuid, guardian uuid) returns boolean language sql stable as $$
 select exists(
  select 1 from guardian_chat_grants grant_row
  join guardian_links g on g.id=grant_row.guardian_link_id
  join users u on u.id=grant_row.guardian_id and u.erased_at is null
  where grant_row.id=grant_id and grant_row.relation_id=relation and grant_row.guardian_id=guardian
    and grant_row.revoked_at is null and g.status='active' and g.guardian_id=guardian
 )
$$;

create function active_chat_participant(conv uuid, org uuid, participant uuid) returns boolean language sql stable as $$
 select exists(
  select 1 from conversations c join relations r on r.organization_id=c.organization_id
   and r.tutor_id=c.tutor_id and r.status='active'
   and ((c.guardian_chat_grant_id is null and r.student_id=c.student_id) or (c.guardian_chat_grant_id is not null and r.id=c.relation_id))
  join users u on u.id=participant and u.organization_id=c.organization_id and u.erased_at is null
  join users child on child.id=r.student_id and child.erased_at is null
  where c.id=conv and c.organization_id=org and (c.guardian_id is null or u.role<>'admin') and participant in(c.tutor_id,coalesce(c.guardian_id,c.student_id))
   and (c.guardian_chat_grant_id is null or active_guardian_chat(c.guardian_chat_grant_id,r.id,c.guardian_id))
 )
$$;

create or replace function assign_message_sequence() returns trigger language plpgsql as $$ begin
 update conversations c set last_message_sequence=c.last_message_sequence+1
 where c.id=new.conversation_id and active_chat_participant(c.id,new.organization_id,new.author_id)
 returning c.last_message_sequence into new.sequence;
 if not found then raise exception 'message participant required' using errcode='23514'; end if;
 new.created_at=clock_timestamp();
 return new;
end $$;

create or replace function validate_message_cursor() returns trigger language plpgsql as $$ begin
 if not exists(select 1 from conversations c where c.id=new.conversation_id and new.last_sequence<=c.last_message_sequence
    and active_chat_participant(c.id,c.organization_id,new.user_id))
 or TG_OP='UPDATE' and (new.conversation_id,new.user_id) is distinct from(old.conversation_id,old.user_id)
 or TG_OP='UPDATE' and new.last_sequence<old.last_sequence then
  raise exception 'invalid message cursor' using errcode='23514';
 end if;
 return new;
end $$;

alter function chat_reference_available(uuid,uuid,uuid) rename to student_chat_reference_available;
create function chat_reference_available(conv uuid, assignment uuid, lesson uuid) returns boolean language sql stable as $$
 select case when c.guardian_chat_grant_id is null then student_chat_reference_available(conv,assignment,lesson)
 else assignment is null and lesson is null and active_chat_participant(c.id,c.organization_id,c.tutor_id) end
 from conversations c where c.id=conv
$$;

alter table notifications add column chat_conversation_id uuid references conversations(id) on delete cascade;
update notifications n set chat_conversation_id=m.conversation_id,body='Новое сообщение в Репете'
from messages m where n.idempotency_key='message:'||m.id::text
 and n.organization_id=m.organization_id and n.href='/messages?conversation='||m.conversation_id::text;
