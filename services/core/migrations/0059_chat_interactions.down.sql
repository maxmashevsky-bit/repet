drop table chat_notification_preferences;
drop index messages_reply_target;
alter table messages drop constraint messages_reply_not_self, drop constraint messages_reply_in_conversation,
    drop constraint messages_conversation_message_key, drop column reply_to_id;
