-- The checks that migration 000317 widened are asked of the rows there are.
-- It reads each table, which goes on being read and written meanwhile.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';
ALTER TABLE bot_chat_turns VALIDATE CONSTRAINT bot_chat_turns_kind_check;
ALTER TABLE bot_runs VALIDATE CONSTRAINT bot_runs_kind_check;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
