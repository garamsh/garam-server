-- An organization's model API keys, sealed for a garam-run cluster's
-- gateway (ADR-0247 decision 4, ADR-0307).
--
-- garam seals a key with the public key of the cluster's gateway the
-- moment it is entered, puts it in the cluster's Machine API, and keeps
-- here the sealed value and what the gateway is told with it, never the
-- key: nothing garam holds opens `sealed`. binding is the name of the
-- caller's secret in the cluster, a digest of the organization and the
-- name (grn.ModelKeyBinding), and key_id the gateway key it is sealed
-- to. allowed_models empty is every model, and a limit of 0 none. A key
-- goes with its organization.
CREATE TABLE model_keys (
    org_grn             text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name                text NOT NULL CHECK (char_length(name) <= 63
                            AND name ~ '^[a-z0-9]([-a-z0-9]*[a-z0-9])?$'),
    cluster             text NOT NULL CHECK (char_length(cluster) BETWEEN 1 AND 63),
    provider            text NOT NULL CHECK (provider IN ('anthropic', 'openai')),
    allowed_models      text[] NOT NULL DEFAULT '{}',
    requests_per_minute bigint NOT NULL DEFAULT 0 CHECK (requests_per_minute >= 0),
    tokens_per_day      bigint NOT NULL DEFAULT 0 CHECK (tokens_per_day >= 0),
    binding             text NOT NULL UNIQUE,
    key_id              text NOT NULL,
    sealed              text NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, name)
);
