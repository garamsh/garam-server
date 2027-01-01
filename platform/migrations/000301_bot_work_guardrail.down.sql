SET LOCAL lock_timeout = '5s';

DELETE FROM bot_work_settings WHERE changed_at IS NULL;

ALTER TABLE bot_work_settings
    ALTER COLUMN changed_at SET NOT NULL,
    DROP COLUMN guardrail_grn;
