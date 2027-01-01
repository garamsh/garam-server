-- A released database is not taken back below this.
DROP INDEX bot_runs_split_source_of_task;
DROP INDEX bot_runs_split_from;
ALTER TABLE bot_runs DROP COLUMN split_from;
