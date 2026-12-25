-- An account can be erased while an organization keeps who invited and who
-- accepted (garam ADR-0420): an invitation names both by GRN alone, as
-- every other record of who made something does.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';
ALTER TABLE invitations
    DROP CONSTRAINT invitations_created_by_fkey,
    DROP CONSTRAINT invitations_accepted_by_fkey;

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled', 'deleted'));
