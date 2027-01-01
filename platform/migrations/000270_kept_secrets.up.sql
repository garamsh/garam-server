-- What an operation that answers a secret would have answered a bot,
-- kept for a person to take once (ADR-0473 decision 8). The answer is
-- sealed under the organization's space key.
CREATE TABLE kept_secrets (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- The person it waits for.
    for_grn     text NOT NULL,
    bot_grn     text NOT NULL,
    -- The operationId that made the secret.
    operation   text NOT NULL CHECK (operation IN (
        'issueOperatorKey', 'createInvitation', 'createInstance',
        'reissueInstanceRegistrationToken')),
    -- What the secret is of.
    of_grn      text NOT NULL,
    answer      bytea NOT NULL,
    key_version integer NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL
);

CREATE INDEX kept_secrets_waiting ON kept_secrets (org_grn, for_grn, created_at DESC);
CREATE INDEX kept_secrets_for ON kept_secrets (for_grn);
CREATE INDEX kept_secrets_expiry ON kept_secrets (expires_at);
