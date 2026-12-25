-- An account whose deletion was asked for, and when erasing it began
-- (garam ADR-0420). The date it is erased on is the application's to add.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

-- A membership whose suspended_at is the account's deletion_requested_at
-- was suspended by the request, and one suspended at any other time by an
-- administrator.
ALTER TABLE users
    ADD COLUMN deletion_requested_at timestamptz,
    ADD COLUMN deletion_started_at timestamptz,
    ADD CONSTRAINT users_deletion_is_asked_first
        CHECK (deletion_started_at IS NULL OR deletion_requested_at IS NOT NULL);
CREATE INDEX users_deletion_idx ON users (deletion_requested_at) WHERE deletion_requested_at IS NOT NULL;

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled'));
