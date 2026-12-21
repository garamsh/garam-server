-- The turns go back to being read in the order they were created, and
-- a notice is no longer told apart from the bot's answer.
ALTER TABLE bot_chat_turns DROP COLUMN IF EXISTS reply_is_notice;
DROP INDEX IF EXISTS bot_chat_turns_ready_idx;
CREATE INDEX bot_chat_turns_ready_idx ON bot_chat_turns (bot_grn, created_at, id) WHERE completed_at IS NULL;
ALTER TABLE bot_chat_turns DROP COLUMN IF EXISTS message_seq;
