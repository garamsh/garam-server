-- The constraints take a supervisor again. The bots and credential
-- events the up migration deleted are not restored.

ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_credential;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_credential
    CHECK (credential IN ('operator_certificate', 'supervisor_certificate', 'supervisor_credential',
                          'bot_access_token', 'instance_registration_token'));

ALTER TABLE bot_assignments
    DROP CONSTRAINT bot_assignments_assignee_service_type,
    ADD CONSTRAINT bot_assignments_assignee_service_type
        CHECK (grn_service(assignee_grn) = 'iam'
           AND grn_type(assignee_grn) IN ('operator', 'supervisor')) NOT VALID;
