-- A stream and a list of a person's works read a bot's turns of an
-- organization, the latest first (ADR-0418).
SET LOCAL lock_timeout = '5s';

CREATE INDEX bot_chat_turns_viewed_idx ON bot_chat_turns (org_grn, bot_grn, message_seq);
