-- A deletion asked for is forgotten, and the memberships it suspended
-- stay suspended until an administrator resumes them.
SET LOCAL lock_timeout = '5s';
-- What was recorded stays recorded, so the check holds new rows alone.
ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check CHECK (change IN ('password_changed', 'password_reset')) NOT VALID;
ALTER TABLE users
    DROP CONSTRAINT users_deletion_is_asked_first,
    DROP COLUMN deletion_requested_at,
    DROP COLUMN deletion_started_at;
