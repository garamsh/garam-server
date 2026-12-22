-- Dropping a trigger waits for the writes of its table, and every write
-- behind it waits too. A lock that is not had in 5 seconds is given up,
-- so that nobody queues behind the wait, and asked for again, 12 times
-- in all. A run that ends without it is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE org_members, registered_bots, bots, bot_declarations IN ACCESS EXCLUSIVE MODE;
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

DROP TRIGGER presence_declaration_tombstoned ON bot_declarations;
DROP TRIGGER presence_declaration_gone ON bot_declarations;
DROP FUNCTION presence_declaration_gone();
DROP TRIGGER presence_participant_gone ON bots;
DROP TRIGGER presence_participant_gone ON registered_bots;
DROP TRIGGER presence_participant_gone ON org_members;
DROP FUNCTION presence_participant_gone();

CREATE OR REPLACE FUNCTION presence_bot_taken_over()
    RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE presence_states SET status = 'online', since = now(), page = NULL
    WHERE runner = 'bot/' || NEW.bot_grn AND status = 'working';
    RETURN NULL;
END
$$;
