-- An organization's app connections (garam#3120, ADR 0342): an app it
-- signed in to by OAuth, whose tokens garam keeps sealed under the
-- platform's connection key and renews in one place. Every sealed
-- column is bound to the organization, the connection and what it is,
-- so a row's bytes open nowhere else; nothing here holds a token, a
-- client secret or a PKCE verifier in the clear. Rows go with their
-- organization.
CREATE TABLE connections (
    org_grn              text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name                 text NOT NULL CHECK (name ~ '^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$'),
    provider             text NOT NULL CHECK (char_length(provider) BETWEEN 1 AND 64),
    scopes               text[] NOT NULL DEFAULT '{}',
    connected_by         text NOT NULL,
    connected_at         timestamptz NOT NULL DEFAULT now(),
    status               text NOT NULL CHECK (status IN ('connected', 'reconnect_needed')),
    -- The client registered for this connection by RFC 7591; NULL where
    -- the deployment holds the provider's client.
    client_id            text,
    sealed_client_secret bytea,
    sealed_access_token  bytea NOT NULL,
    -- NULL where the provider named no expiry.
    access_expires_at    timestamptz,
    -- NULL where the provider gave no refresh token.
    sealed_refresh_token bytea,
    allow_all_bots       boolean NOT NULL DEFAULT false,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, name)
);

-- The bots a connection allows by name, where it does not allow every
-- bot of its organization. An entry goes with its bot and its
-- connection.
CREATE TABLE connection_allowed_bots (
    org_grn text NOT NULL,
    name    text NOT NULL,
    bot_grn text NOT NULL REFERENCES bots (grn) ON DELETE CASCADE,
    PRIMARY KEY (org_grn, name, bot_grn),
    FOREIGN KEY (org_grn, name) REFERENCES connections (org_grn, name) ON DELETE CASCADE,
    CHECK (grn_org(bot_grn) = grn_id(org_grn))
);

-- A connecting flow between startConnection and its callback, kept ten
-- minutes and spent once. state_hash is the SHA-256 of the state the
-- provider carries back, so the state itself is kept nowhere.
CREATE TABLE connection_flows (
    state_hash           bytea PRIMARY KEY CHECK (octet_length(state_hash) = 32),
    org_grn              text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name                 text NOT NULL,
    provider             text NOT NULL,
    scopes               text[] NOT NULL,
    user_grn             text NOT NULL,
    sealed_verifier      bytea NOT NULL,
    client_id            text,
    sealed_client_secret bytea,
    expires_at           timestamptz NOT NULL
);

CREATE INDEX connection_flows_org_idx ON connection_flows (org_grn, expires_at);

-- One change to an organization's app connections: who connected,
-- disconnected or changed which bots may use one, and when a provider's
-- refusal to renew needed it connected again. No column holds a token.
CREATE TABLE audit_connection_events (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    connection text NOT NULL,
    event      text NOT NULL CHECK (event IN ('connected', 'reconnected', 'disconnected', 'allow_list_changed', 'reconnect_needed')),
    -- The person who acted; NULL for garam's own renewal.
    actor      text,
    at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_connection_events_org_idx ON audit_connection_events (org_grn, at DESC, id DESC);
