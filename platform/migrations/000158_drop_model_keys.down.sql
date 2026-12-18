-- The table as 000136 made it, empty: the sealed values the up migration
-- deleted are not restored.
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
