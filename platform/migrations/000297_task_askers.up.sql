-- Who asked for the work of a task (garam ADR-0481 decision 8; ADR-0496).
--
-- What this adds:
--   bot_runs.task_id: the task a run is on, where it is on one.
--   task_changes.asked_for: of a write by a bot, everybody it was made
--       for. NULL of a write by a bot is that it is not known.
--   tasks.confirmed_by, confirmed_version: the person who confirmed the
--       task and the version they saw.
--
-- What this does to stored rows: nothing. What a bot wrote before this
-- has no asked_for, so who asked for it is not known.
SET LOCAL lock_timeout = '5s';

-- The tables are taken in the order a write of a task takes them.
ALTER TABLE tasks
    ADD COLUMN confirmed_by text,
    ADD COLUMN confirmed_version bigint,
    ADD CONSTRAINT tasks_confirmed_check CHECK ((confirmed_by IS NULL) = (confirmed_version IS NULL));

ALTER TABLE task_changes ADD COLUMN asked_for text[];

ALTER TABLE bot_runs ADD COLUMN task_id uuid;
CREATE INDEX bot_runs_of_task ON bot_runs (org_grn, task_id)
    WHERE task_id IS NOT NULL AND (ended_at IS NULL OR ended = 'cut_off');
