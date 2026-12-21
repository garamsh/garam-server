ALTER TABLE audit_send_events DROP COLUMN owner_grn;
DELETE FROM audit_credential_events WHERE action = 'use';
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_action;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_action
    CHECK (action IN ('issue', 'renew'));
