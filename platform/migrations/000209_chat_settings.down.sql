SET LOCAL lock_timeout = '5s';

DROP INDEX bot_chat_turns_reply_idx;
DROP INDEX org_messages_replied_to_idx;
DROP TABLE bot_chat_forgets;
DROP TABLE org_chat_settings;
