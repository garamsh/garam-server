SET LOCAL lock_timeout = '5s';
-- What was recorded stays recorded, so the check holds new rows alone.
ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check CHECK (change IN ('password_changed')) NOT VALID;
DROP TABLE known_browsers;
DROP TABLE email_codes;
