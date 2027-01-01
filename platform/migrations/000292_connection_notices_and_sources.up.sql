-- Who connected left the organization: its administrators are told whose
-- account a connection still uses (ADR-0477 decision 4). It waits for the
-- commit, so that nothing is told where the connection or the
-- organization goes with them, or where they are put back.
CREATE FUNCTION connections_of_member_left() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice, subject)
    SELECT m.user_grn, c.org_grn, 'event', c.connected_by, 'connection_notice', gen_random_uuid(),
        'connector_left', c.name
    FROM connections c
    JOIN org_members m ON m.org_grn = c.org_grn
        AND m.role IN ('owner', 'admin') AND m.suspended_at IS NULL
    JOIN cowork_parties p ON p.org_grn = m.org_grn AND p.grn = m.user_grn AND p.active
    WHERE c.org_grn = OLD.org_grn AND c.connected_by = OLD.user_grn
        AND NOT EXISTS (SELECT 1 FROM org_members back
            WHERE back.org_grn = OLD.org_grn AND back.user_grn = OLD.user_grn);
    RETURN NULL;
END
$$;
CREATE CONSTRAINT TRIGGER connections_of_member_left AFTER DELETE ON org_members
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION connections_of_member_left();

-- That nobody answers for a bot is told once to each who may configure
-- it (ADR-0483 decision 7), and said no more once somebody answers.
CREATE UNIQUE INDEX inbox_rows_nobody_answers ON inbox_rows (owner_grn, link)
    WHERE notice = 'nobody_answers';

CREATE FUNCTION inbox_rows_of_nobody_answering_ended() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM inbox_rows
    WHERE org_grn = NEW.org_grn AND link = NEW.bot_grn AND notice = 'nobody_answers';
    RETURN NULL;
END
$$;
CREATE TRIGGER inbox_rows_of_nobody_answering_ended AFTER INSERT OR UPDATE OF person_grn ON bot_answerers
    FOR EACH ROW EXECUTE FUNCTION inbox_rows_of_nobody_answering_ended();

-- What was read of a service that asks to be named is shown with its name
-- (garam ADR-0483 §Errata). The record of the calls says which provider a
-- call was of and in which chat turn, and outlives the connection and the
-- run.
ALTER TABLE audit_connection_calls ADD COLUMN provider text, ADD COLUMN turn_id uuid;
CREATE INDEX audit_connection_calls_of_turn ON audit_connection_calls (turn_id)
    WHERE outcome = 'done' AND turn_id IS NOT NULL;
CREATE INDEX audit_connection_calls_of_run ON audit_connection_calls (run_id)
    WHERE outcome = 'done';

CREATE OR REPLACE FUNCTION connection_call_recorded() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO audit_connection_calls
        (call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, allowed_by, outcome, reason,
         provider, turn_id)
    VALUES (NEW.id, NEW.org_grn, NEW.bot_grn, NEW.run_id, NEW.askers, NEW.connection, NEW.tool,
        false, NEW.allowed_by, NEW.state, NEW.reason, NEW.provider, NEW.turn_id)
    ON CONFLICT (call_id) DO UPDATE SET askers = EXCLUDED.askers, allowed_by = EXCLUDED.allowed_by,
        outcome = EXCLUDED.outcome, reason = EXCLUDED.reason, changed_at = now();
    RETURN NULL;
END
$$;
