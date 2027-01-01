SET LOCAL lock_timeout = '5s';

ALTER TABLE tasks
    DROP CONSTRAINT tasks_confirmed_check,
    DROP COLUMN confirmed_by,
    DROP COLUMN confirmed_version;
ALTER TABLE task_changes DROP COLUMN asked_for;
DROP INDEX bot_runs_of_task;
ALTER TABLE bot_runs DROP COLUMN task_id;
