-- Creating a trigger waits for the writes of its table, and every write
-- behind it waits too. A lock that is not had in 5 seconds is given up,
-- so that nobody queues behind the wait, and asked for again, 12 times
-- in all. A run that ends without it is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE org_members, registered_bots, bots, bot_declarations IN SHARE ROW EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

-- A replaced bot's work ends with no report, so the trigger that ends
-- it announces the change as a report does (ADR-0395 decision 4).
CREATE OR REPLACE FUNCTION presence_bot_taken_over()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
DECLARE
    ended record;
BEGIN
    FOR ended IN
        UPDATE presence_states SET status = 'online', since = now(), page = NULL
        WHERE runner = 'bot/' || NEW.bot_grn AND status = 'working'
        RETURNING org_grn
    LOOP
        PERFORM pg_notify('garam_presence', ended.org_grn) WHERE ended.org_grn IS NOT NULL;
    END LOOP;
    RETURN NULL;
END
$$;

-- A member who left, a bot that was deleted and a bot whose
-- registration ended are no longer listed, and no report says so, so
-- each is announced as it happens.
CREATE FUNCTION presence_participant_gone()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM pg_notify('garam_presence', OLD.org_grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER presence_participant_gone
    AFTER DELETE ON org_members
    FOR EACH ROW
    EXECUTE FUNCTION presence_participant_gone();

CREATE TRIGGER presence_participant_gone
    AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW
    WHEN (OLD.state = 'active' AND NEW.state <> 'active')
    EXECUTE FUNCTION presence_participant_gone();

CREATE TRIGGER presence_participant_gone
    AFTER DELETE ON bots
    FOR EACH ROW
    EXECUTE FUNCTION presence_participant_gone();

CREATE FUNCTION presence_declaration_gone()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM pg_notify('garam_presence', i.org_grn) FROM instances i WHERE i.grn = OLD.instance_grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER presence_declaration_gone
    AFTER DELETE ON bot_declarations
    FOR EACH ROW
    EXECUTE FUNCTION presence_declaration_gone();

CREATE TRIGGER presence_declaration_tombstoned
    AFTER UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW
    WHEN (NEW.tombstoned AND NOT OLD.tombstoned)
    EXECUTE FUNCTION presence_declaration_gone();
