-- The live channel a cluster's connector dials (garam root ADR-0338)
-- and the preview of a bot workspace's guest port it carries (garam
-- root ADR-0343, ADR-0346).
--
-- The connector's apps, an organization's own and the default
-- cluster's, reach the channel's route on the machine listener beside
-- their declarations and reports.
UPDATE apps
SET machine_operations = array_append(machine_operations,
                                      'GET /cluster-connection/v1alpha2/clusters/self/channel')
WHERE slug IN ('garam-bot-connector', 'garam-default-cluster')
  AND NOT ('GET /cluster-connection/v1alpha2/clusters/self/channel' = ANY (machine_operations));

-- Which replica of `serve machine` holds each record's channel, at the
-- relay address `serve api` reaches it on. One row per record: a
-- channel opened again replaces the row, and a channel's end removes
-- it only where it is still that replica's.
CREATE TABLE live_channels (
    record    text PRIMARY KEY,
    relay     text NOT NULL CHECK (relay ~ '^https://[^/]+$'),
    opened_at timestamptz NOT NULL DEFAULT now()
);

-- A person's session at one preview host, a guest port of one Sandbox.
-- Only hashes of the one-time code and of the cookie's token are kept.
-- The code is taken once and lapses within a minute; the session lapses
-- at expires_at. Rows go with their organization and their person.
CREATE TABLE preview_sessions (
    token_hash      bytea PRIMARY KEY,
    code_hash       bytea UNIQUE,
    code_expires_at timestamptz,
    user_grn        text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    org_grn         text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_id          text NOT NULL,
    workspace       text NOT NULL,
    sandbox         text NOT NULL CHECK (sandbox ~ '^[0-9a-f]{32}$'),
    port            integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CHECK ((code_hash IS NULL) = (code_expires_at IS NULL))
);

CREATE INDEX preview_sessions_expires_idx ON preview_sessions (expires_at);
