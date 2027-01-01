-- A lock that is not had in 5 seconds is given up, so that nobody queues
-- behind the wait, and asked for again, 12 times in all. A run that ends
-- without it is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs IN SHARE ROW EXCLUSIVE MODE;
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

DELETE FROM inbox_rows WHERE of_type = 'event';
DROP INDEX inbox_rows_of_link;
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_of_check,
    DROP CONSTRAINT inbox_rows_event,
    DROP COLUMN service,
    DROP COLUMN event,
    DROP COLUMN event_kind,
    DROP COLUMN locator,
    DROP COLUMN gone_at,
    ALTER COLUMN org_grn SET NOT NULL,
    ALTER COLUMN of_id SET NOT NULL,
    ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL)
        OR (kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL)
        OR (kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL)
        OR (kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL
            AND notice IS NOT NULL AND company IS NULL));
DROP TABLE notice_moving;
DROP TABLE cowork_events;
