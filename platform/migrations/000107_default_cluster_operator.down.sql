DELETE FROM audit_credential_events WHERE credential = 'instance_registration_token';
ALTER TABLE audit_credential_events
    DROP CONSTRAINT audit_credential_events_credential,
    ADD CONSTRAINT audit_credential_events_credential CHECK (credential IN (
        'operator_certificate', 'supervisor_certificate', 'supervisor_credential', 'agent_token'));
DROP TABLE default_cluster_operator;
