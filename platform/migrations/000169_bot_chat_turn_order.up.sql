-- A bot's chat turns are handed out in the order their messages
-- committed (ADR-0364): the seq of the chat message, which the
-- organization's chat lock assigns in commit order, rather than
-- created_at, which a transaction that began earlier can carry past one
-- that committed first.
ALTER TABLE bot_chat_turns ADD COLUMN message_seq bigint;
UPDATE bot_chat_turns t SET message_seq = m.seq FROM org_messages m WHERE m.id = t.message_id;
ALTER TABLE bot_chat_turns ALTER COLUMN message_seq SET NOT NULL;

DROP INDEX bot_chat_turns_ready_idx;
CREATE INDEX bot_chat_turns_ready_idx ON bot_chat_turns (bot_grn, message_seq) WHERE completed_at IS NULL;

-- A turn's answer may be garam's notice in the bot's name, which a late
-- answer of the bot's own follows rather than being dropped.
ALTER TABLE bot_chat_turns ADD COLUMN reply_is_notice boolean NOT NULL DEFAULT false;
