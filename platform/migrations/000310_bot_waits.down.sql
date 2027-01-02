SET LOCAL lock_timeout = '5s';

-- The release before this one wrote no turn of a wait, and hands none out.
DELETE FROM bot_chat_turns WHERE kind = 'wait';
DROP INDEX bot_chat_turns_of_message;
DROP INDEX bot_chat_turns_one_of_message;
ALTER TABLE bot_chat_turns ADD CONSTRAINT bot_chat_turns_message_id_key UNIQUE (message_id);

DROP TRIGGER bot_waits_clear_declaration ON bot_declarations;
DROP FUNCTION bot_waits_clear_declaration();
DROP TABLE bot_waits;
