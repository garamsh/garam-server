-- The events of a bot's exchange go with the columns that named them.

DELETE FROM audit_credential_events WHERE credential = 'bot_delegation';
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_delegation;
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_credential;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_credential
    CHECK (credential IN ('operator_certificate', 'bot_access_token', 'instance_registration_token'));
ALTER TABLE audit_credential_events
    DROP COLUMN audience,
    DROP COLUMN device_grn,
    DROP COLUMN owner_grn;

DROP TABLE instance_workload_identities;
