-- What the task a bot's answer ended failed for (garam ADR-0491).
--
-- What this adds:
--   org_messages.failure: the reason, one of an open enumeration the bot
--       names, null on every other message. It is no word of the chat, so
--       it is not sealed.
--   org_messages.failure_alone: whether the message's body is only a
--       sentence of that reason.
--
-- What this does to stored rows: nothing. No message of before names one.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_messages
    ADD COLUMN failure text,
    ADD COLUMN failure_alone boolean NOT NULL DEFAULT false;
