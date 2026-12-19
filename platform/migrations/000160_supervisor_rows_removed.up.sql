-- The rows that still name a supervisor go (garam ADR-0345,
-- garam-server#42). 000149 left a bot a supervisor held in place and
-- kept the credential events recorded for a supervisor, but since
-- garam#3081 withdrew the supervisor GRN type neither parses: such a
-- bot made its organization's bot list answer an internal error, and
-- the events could not be read.
--
-- A bot whose assignment names a supervisor is deleted with its group
-- and project memberships; its assignment, execution, activations,
-- tokens and events go by the references that cascade from bots. The
-- deletes mark the bot through the triggers on bots, group_members and
-- project_members, so a feed that is on delivers its delete. Nothing
-- here opens a subtransaction, which would hide those marks from the
-- feed (ADR-0165).
--
-- Every credential event of a supervisor, or of a supervisor's
-- certificate or credential, is deleted too. The evidence of a
-- supervisor's machine authentications stays, as 000149 kept it: only
-- the inventory query reads it, and it parses no GRN.
--
-- The notice counts what went, so the operator applying this sees it.

DO $$
DECLARE
    bots_deleted integer;
    events_deleted integer;
BEGIN
    DELETE FROM group_members WHERE member_grn IN
        (SELECT bot_grn FROM bot_assignments WHERE grn_type(assignee_grn) = 'supervisor');
    DELETE FROM project_members WHERE member_grn IN
        (SELECT bot_grn FROM bot_assignments WHERE grn_type(assignee_grn) = 'supervisor');
    DELETE FROM bots WHERE grn IN
        (SELECT bot_grn FROM bot_assignments WHERE grn_type(assignee_grn) = 'supervisor');
    GET DIAGNOSTICS bots_deleted = ROW_COUNT;

    DELETE FROM audit_credential_events
    WHERE grn_type(subject_grn) = 'supervisor'
       OR credential IN ('supervisor_certificate', 'supervisor_credential');
    GET DIAGNOSTICS events_deleted = ROW_COUNT;

    RAISE NOTICE '000160: deleted % bot(s) a supervisor held and % credential event(s) of a supervisor',
        bots_deleted, events_deleted;
END
$$;

-- An assignment names an operator alone from here.
ALTER TABLE bot_assignments
    DROP CONSTRAINT bot_assignments_assignee_service_type,
    ADD CONSTRAINT bot_assignments_assignee_service_type
        CHECK (grn_service(assignee_grn) = 'iam'
           AND grn_type(assignee_grn) = 'operator') NOT VALID;

-- No credential of a supervisor is recorded or kept.
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_credential;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_credential
    CHECK (credential IN ('operator_certificate', 'bot_access_token', 'instance_registration_token'));
