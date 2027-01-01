SET LOCAL lock_timeout = '5s';

DROP TRIGGER task_comments_deep ON task_comments;
DROP TRIGGER task_changes_deep ON task_changes;
DROP FUNCTION words_deep();
ALTER TABLE task_comments DROP COLUMN asked_for, DROP COLUMN depth;
ALTER TABLE task_changes DROP COLUMN depth;

-- A turn of no message is one a server of before cannot hand out.
DELETE FROM bot_chat_turns WHERE message_id IS NULL;
ALTER TABLE bot_chat_turns
    DROP CONSTRAINT bot_chat_turns_message_check,
    DROP COLUMN begun_at,
    DROP COLUMN kind,
    ALTER COLUMN message_id SET NOT NULL;

DROP TABLE bot_run_rows;

UPDATE bot_runs SET ended = 'cut_off' WHERE ended = 'set_aside';
ALTER TABLE bot_run_askers DROP COLUMN added_midway;
DROP INDEX bot_runs_starts_of_org;
DROP INDEX bot_runs_of_conversation;
ALTER TABLE bot_runs
    DROP CONSTRAINT bot_runs_ended_check,
    DROP COLUMN task_version,
    DROP COLUMN restarted_at,
    DROP COLUMN depth,
    DROP COLUMN conversation;
ALTER TABLE bot_runs ADD CONSTRAINT bot_runs_ended_check
    CHECK (ended IN ('done', 'failed', 'stopped', 'cut_off', 'not_begun', 'not_chosen'));

DROP INDEX inbox_rows_waiting;
ALTER TABLE inbox_rows DROP COLUMN weigh_after, DROP COLUMN started;
