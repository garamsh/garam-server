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
    DROP CONSTRAINT inbox_rows_of_kind,
    DROP CONSTRAINT inbox_rows_of_type_check,
    DROP CONSTRAINT inbox_rows_kind_check,
    DROP CONSTRAINT inbox_rows_event,
    DROP COLUMN service,
    DROP COLUMN event,
    DROP COLUMN event_kind,
    DROP COLUMN locator,
    DROP COLUMN gone_at,
    ALTER COLUMN org_grn SET NOT NULL,
    ALTER COLUMN of_id SET NOT NULL,
    ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task', 'company')),
    ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment', 'company')),
    ADD CONSTRAINT inbox_rows_of_kind CHECK (
        (kind = 'task') = (task_id IS NOT NULL)
        AND (kind = 'company') = (company IS NOT NULL)
        AND (kind = 'company') = (of_type = 'company'));
DROP TABLE notice_moving;
DROP TABLE cowork_events;
