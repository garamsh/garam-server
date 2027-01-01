SET LOCAL lock_timeout = '5s';

ALTER TABLE org_messages
    DROP COLUMN IF EXISTS failure_alone,
    DROP COLUMN IF EXISTS failure;
