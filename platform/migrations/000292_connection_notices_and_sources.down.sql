DROP TRIGGER inbox_rows_of_nobody_answering_ended ON bot_answerers;
DROP FUNCTION inbox_rows_of_nobody_answering_ended();
DROP INDEX inbox_rows_nobody_answers;
DROP TRIGGER connections_of_member_left ON org_members;
DROP FUNCTION connections_of_member_left();
DELETE FROM inbox_rows WHERE notice IN ('connector_left', 'nobody_answers');
CREATE OR REPLACE FUNCTION connection_call_recorded() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO audit_connection_calls
        (call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, allowed_by, outcome, reason)
    VALUES (NEW.id, NEW.org_grn, NEW.bot_grn, NEW.run_id, NEW.askers, NEW.connection, NEW.tool,
        false, NEW.allowed_by, NEW.state, NEW.reason)
    ON CONFLICT (call_id) DO UPDATE SET askers = EXCLUDED.askers, allowed_by = EXCLUDED.allowed_by,
        outcome = EXCLUDED.outcome, reason = EXCLUDED.reason, changed_at = now();
    RETURN NULL;
END
$$;
DROP INDEX audit_connection_calls_of_turn, audit_connection_calls_of_run;
ALTER TABLE audit_connection_calls DROP COLUMN provider, DROP COLUMN turn_id;
