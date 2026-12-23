-- What an errand's bot writes and what it read before (garam ADR-0398
-- decision 13; garam-server ADR-0395 decisions 14, 16 and 19).
--
-- cowork_errand_reads: the pages each conversation of a task and a bot
--     has read. page_id has no foreign key: a page that is deleted was
--     read all the same.
-- errand_id of a move, a change and a comment: the errand its writer,
--     the bot, made it on. An errand's ID is its owner's, so the row is
--     found by the bot beside it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE cowork_errand_reads (
    node_id      uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    bot_grn      text NOT NULL,
    conversation integer NOT NULL CHECK (conversation > 0),
    page_id      uuid NOT NULL,
    read_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, bot_grn, conversation, page_id)
);

CREATE INDEX cowork_errands_bot ON cowork_errands (bot_grn, id);

ALTER TABLE cowork_task_moves ADD COLUMN errand_id uuid;
ALTER TABLE cowork_changes ADD COLUMN errand_id uuid;
ALTER TABLE cowork_comments ADD COLUMN errand_id uuid;

ALTER TABLE cowork_errands
    DROP CONSTRAINT cowork_errands_over_why_check,
    ADD CONSTRAINT cowork_errands_over_why_check CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'returned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left', 'device_gone', 'unreadable'));
