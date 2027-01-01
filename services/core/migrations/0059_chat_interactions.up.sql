alter table messages add column reply_to_id uuid;
alter table messages add constraint messages_conversation_message_key unique (conversation_id,id);
alter table messages add constraint messages_reply_in_conversation
    foreign key (conversation_id,reply_to_id) references messages(conversation_id,id) on delete set null (reply_to_id);
alter table messages add constraint messages_reply_not_self check (reply_to_id<>id);
create index messages_reply_target on messages(conversation_id,reply_to_id) where reply_to_id is not null;

create table chat_notification_preferences (
    conversation_id uuid not null references conversations(id) on delete cascade,
    user_id uuid not null references users(id) on delete cascade,
    muted boolean not null,
    primary key (conversation_id,user_id)
);
