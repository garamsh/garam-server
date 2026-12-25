-- An invitation may name an account erased since, and one stays recorded as
-- deleted, so each constraint holds new rows alone.
SET LOCAL lock_timeout = '5s';
ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled')) NOT VALID;
ALTER TABLE invitations
    ADD CONSTRAINT invitations_created_by_fkey FOREIGN KEY (created_by) REFERENCES users (grn) NOT VALID,
    ADD CONSTRAINT invitations_accepted_by_fkey FOREIGN KEY (accepted_by) REFERENCES users (grn) NOT VALID;
