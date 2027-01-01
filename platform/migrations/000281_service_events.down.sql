SET LOCAL lock_timeout = '5s';

DELETE FROM inbox_rows WHERE kind = 'event';
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_of_kind,
    DROP CONSTRAINT inbox_rows_of_type_check,
    DROP CONSTRAINT inbox_rows_kind_check,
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
