-- garam's name of the conversation a person has with a bot placed on a
-- cluster, which the bot's process continues from one chat turn to the
-- next (ADR-0403). It is drawn at random and kept here alone: neither
-- the person nor the bot chooses or is shown it. Deleting the row, as a
-- deleted chat does, gives the next turn another name.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_chat_contexts (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    person_grn text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_grn, bot_grn, person_grn)
);
