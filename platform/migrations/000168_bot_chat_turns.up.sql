-- One row per message a person posts to a bot an organization placed
-- on a cluster: the bot's chat turn (ADR-0360). A turn is the person's
-- instruction to the bot, kept apart from the messages table, whose
-- mailbox carries what bots send each other as material to read
-- (ADR-0321). The turn is written in the transaction that keeps the
-- chat message, so a message the chat holds is a turn its bot is handed,
-- and one the chat refused is none.
--
-- What the person wrote is the chat message's, read through message_id,
-- and leaves with it. The claim columns are the mailbox's (ADR-0018,
-- ADR-0194): a hand-out spends an attempt and holds the turn for a
-- lease measured by Postgres, the holder is the key of the polling
-- process, and the next poll's cursor completes the turn. reply_id is
-- the bot's answer in the conversation, one per turn.
CREATE TABLE bot_chat_turns (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn          text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn          text NOT NULL,
    message_id       uuid NOT NULL UNIQUE REFERENCES org_messages (id) ON DELETE CASCADE,
    traceparent      text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    attempts         integer NOT NULL DEFAULT 0,
    claim_id         uuid,
    claim_holder     text,
    claim_expires_at timestamptz,
    completed_at     timestamptz,
    reply_id         uuid REFERENCES org_messages (id) ON DELETE SET NULL
);

-- A poll reads a bot's turns not yet completed, oldest first.
CREATE INDEX bot_chat_turns_ready_idx ON bot_chat_turns (bot_grn, created_at, id) WHERE completed_at IS NULL;
