-- What a cluster's workloads prove themselves by at a bot's exchange
-- (ADR-0362 decision 8): one row per instance, the kind, the issuer or
-- trust domain, the subject the connector runs as, and the key set its
-- tokens are checked against. garam checks against these keys and
-- fetches none from the issuer, so a row is replaced whole when the
-- instance sends its keys again.
CREATE TABLE instance_workload_identities (
    instance_grn text PRIMARY KEY REFERENCES instances (grn) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('kubernetes', 'spiffe')),
    issuer       text NOT NULL CHECK (length(issuer) BETWEEN 1 AND 2048),
    subject      text NOT NULL CHECK (length(subject) BETWEEN 1 AND 2048),
    jwks         jsonb NOT NULL CHECK (jsonb_typeof(jwks -> 'keys') = 'array'),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Each answer of a bot's exchange is a credential event naming the
-- owner, the bot as the subject, the device and the audience (ADR-0362
-- decision 4). A refusal names what it read before it was refused.
ALTER TABLE audit_credential_events
    ADD COLUMN owner_grn  text,
    ADD COLUMN device_grn text,
    ADD COLUMN audience   text CHECK (length(audience) <= 2048);
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_credential;
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_credential
    CHECK (credential IN ('operator_certificate', 'bot_access_token', 'instance_registration_token',
                          'bot_delegation'));
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_delegation
    CHECK (credential = 'bot_delegation' OR (owner_grn IS NULL AND device_grn IS NULL AND audience IS NULL));
