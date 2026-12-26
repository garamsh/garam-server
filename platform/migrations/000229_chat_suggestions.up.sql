-- Whether a person stopped the suggestions of one of their chats
-- (ADR-0423). No suggestion itself is kept.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_chat_settings ADD COLUMN suggest_off boolean NOT NULL DEFAULT false;
