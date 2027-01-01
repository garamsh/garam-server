-- What this loses: every ask that waits, every call kept with what it
-- said, and the audit's record of connection calls.
SET LOCAL lock_timeout = '5s';

DELETE FROM inbox_rows WHERE kind IN ('request', 'event');
DROP INDEX inbox_rows_of_call;
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task'));
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment'));
ALTER TABLE inbox_rows ALTER COLUMN task_id SET NOT NULL;
ALTER TABLE inbox_rows DROP COLUMN notice, DROP COLUMN subject;
DROP TRIGGER connection_calls_of_answerer_moved ON bot_answerers;
DROP FUNCTION connection_calls_of_answerer_moved();
DROP TRIGGER connection_calls_of_turn_canceled ON bot_chat_turns;
DROP TRIGGER connection_calls_of_run_canceled ON bot_runs;
DROP TRIGGER connection_calls_of_gift_canceled ON connection_bots;
DROP TABLE connection_calls;
DROP FUNCTION connection_calls_shown_again();
DROP TABLE audit_connection_calls;
DROP FUNCTION connection_calls_of_turn_canceled();
DROP FUNCTION connection_calls_of_run_canceled();
DROP FUNCTION connection_calls_of_gift_canceled();
DROP FUNCTION connection_call_recorded();
