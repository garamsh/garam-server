-- Until when the limits on starts hold a row of a bot's Inbox, so that
-- whoever reads its task is told when it is to start (garam ADR-0481
-- decision 16).
--
-- The lock is tried for with lock_timeout, so that a statement that
-- holds the table keeps no later one queued behind this.
SET LOCAL lock_timeout = '1s';

DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE inbox_rows IN ACCESS EXCLUSIVE MODE;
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

ALTER TABLE inbox_rows ADD COLUMN limit_until timestamptz;
