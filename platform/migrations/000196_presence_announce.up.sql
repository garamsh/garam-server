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
