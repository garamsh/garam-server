-- The operator the deployment registers as the default cluster's: the
-- one operator that lists the default instances and obtains a
-- registration token for each (ADR-0246 decision 3). One row at most,
-- written by `garam default-cluster operator`, and removed with the
-- operator.
CREATE TABLE default_cluster_operator (
    singleton    boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    operator_grn text NOT NULL REFERENCES operators (grn) ON DELETE CASCADE
);

-- A registration token handed to the default cluster's connector is a
-- credential event of the instance's organization.
ALTER TABLE audit_credential_events
    DROP CONSTRAINT audit_credential_events_credential,
    ADD CONSTRAINT audit_credential_events_credential CHECK (credential IN (
        'operator_certificate', 'supervisor_certificate', 'supervisor_credential', 'agent_token',
        'instance_registration_token'));
