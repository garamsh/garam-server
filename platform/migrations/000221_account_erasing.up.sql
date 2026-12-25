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

-- What erasing an account finds the person's rows by.
CREATE INDEX connections_connected_by_idx ON connections (connected_by);
CREATE INDEX contact_intros_entry_idx ON contact_intros (entry_grn);
CREATE INDEX cowork_room_members_member_idx ON cowork_room_members (member_grn);
CREATE INDEX cowork_task_laters_user_idx ON cowork_task_laters (user_grn);
CREATE INDEX org_chat_reads_reader_idx ON org_chat_reads (reader_grn);
CREATE INDEX org_chat_settings_owner_idx ON org_chat_settings (owner_grn);
CREATE INDEX org_presence_participant_idx ON org_presence (participant_grn);

-- The ledgers of deletions saved from this database, and those restored
-- into it to the end: neither is restored into it (deployment-needs.md
-- §Restoring a backup).
CREATE TABLE account_deletion_ledgers (
    id          uuid PRIMARY KEY,
    saved_at    timestamptz NOT NULL DEFAULT now(),
    restored_at timestamptz
);
