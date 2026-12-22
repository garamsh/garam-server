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

-- A member who left and a bot whose registration ended are no longer
-- listed, and no report says so, so each is announced as it happens.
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
