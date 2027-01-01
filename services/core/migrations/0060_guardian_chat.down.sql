-- Refuse rollback when it would collapse or discard new private histories.
do $$ begin
 if exists(select 1 from conversations where guardian_chat_grant_id is not null) then
  raise exception 'guardian chat history requires a forward migration';
 end if;
end $$;
alter table notifications drop column chat_conversation_id;
drop function chat_reference_available(uuid,uuid,uuid);
alter function student_chat_reference_available(uuid,uuid,uuid) rename to chat_reference_available;

create or replace function assign_message_sequence() returns trigger language plpgsql as $$ begin
 update conversations c set last_message_sequence=c.last_message_sequence+1
 where c.id=new.conversation_id and c.organization_id=new.organization_id
 and new.author_id in(c.tutor_id,c.student_id)
 and exists(select 1 from users u where u.id=new.author_id and u.organization_id=c.organization_id)
 and exists(select 1 from relations r where r.organization_id=c.organization_id and r.tutor_id=c.tutor_id and r.student_id=c.student_id and r.status='active')
 returning c.last_message_sequence into new.sequence;
 if not found then raise exception 'message participant required' using errcode='23514'; end if;
 new.created_at=clock_timestamp();
 return new;
end $$;

create or replace function validate_message_cursor() returns trigger language plpgsql as $$ begin
 if not exists(select 1 from conversations c join users u on u.id=new.user_id and u.organization_id=c.organization_id
 where c.id=new.conversation_id and new.user_id in(c.tutor_id,c.student_id) and new.last_sequence<=c.last_message_sequence
 and exists(select 1 from relations r where r.organization_id=c.organization_id and r.tutor_id=c.tutor_id and r.student_id=c.student_id and r.status='active'))
 or TG_OP='UPDATE' and (new.conversation_id,new.user_id) is distinct from(old.conversation_id,old.user_id)
 or TG_OP='UPDATE' and new.last_sequence<old.last_sequence then
  raise exception 'invalid message cursor' using errcode='23514';
 end if;
 return new;
end $$;

drop function active_chat_participant(uuid,uuid,uuid);
drop function active_guardian_chat(uuid,uuid,uuid);
drop trigger guardian_conversation_scope on conversations;
drop function validate_guardian_conversation();
drop index conversations_guardian_inbox;
alter table conversations drop constraint conversation_guardian_shape, drop column guardian_id, drop column guardian_chat_grant_id;
alter table conversations alter column student_id set not null;
drop trigger guardian_chat_end_relation on relations;
drop trigger guardian_chat_end_link on guardian_links;
drop function revoke_guardian_chat_grants();
drop table guardian_chat_grants;
drop function validate_guardian_chat_grant();
