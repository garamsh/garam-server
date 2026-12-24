-- What a person calls one of their chats and whether they put it away,
-- and the conversations a bot's process has yet to forget (ADR-0413).
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

CREATE TABLE org_chat_settings (
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    owner_grn    text NOT NULL,
    conversation text NOT NULL,
    name         text NOT NULL DEFAULT '' CHECK (char_length(name) <= 80),
    archived     boolean NOT NULL DEFAULT false,
    PRIMARY KEY (org_grn, owner_grn, conversation)
);

-- The names of deleted conversations, kept until the bot's process says
-- it holds nothing of them. seq is the order they were deleted in.
CREATE TABLE bot_chat_forgets (
    context_id uuid PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    seq        bigint NOT NULL GENERATED ALWAYS AS IDENTITY
);

CREATE INDEX bot_chat_forgets_bot_idx ON bot_chat_forgets (bot_grn, seq);

-- Deleting a message sets these to NULL, which without an index reads
-- the whole table once for each message of a deleted chat.
CREATE INDEX org_messages_replied_to_idx ON org_messages (replied_to)
    WHERE replied_to IS NOT NULL;
CREATE INDEX bot_chat_turns_reply_idx ON bot_chat_turns (reply_id)
    WHERE reply_id IS NOT NULL;
