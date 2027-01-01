SET LOCAL lock_timeout = '5s';

-- The release before this one wrote none, and hands none out.
DELETE FROM bot_chat_turns WHERE kind = 'automation';
DROP INDEX bot_chat_turns_of_automation;
ALTER TABLE bot_chat_turns DROP CONSTRAINT bot_chat_turns_automation_check, DROP COLUMN automation_id;
