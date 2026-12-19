-- Each access token a cluster's connector asked for, for one of its
-- workspaces, by cluster-connection v1alpha1 CTOK, and each refusal
-- (garam ADR-0344): the record, the Bot, the Sandbox, the connection
-- and what the request came to, and never the token (CTOK-5).
CREATE TABLE audit_connection_tokens (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn           text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    instance_grn      text NOT NULL,
    bot_grn           text NOT NULL,
    sandbox_namespace text NOT NULL,
    sandbox_name      text NOT NULL,
    sandbox_uid       text NOT NULL,
    connection        text NOT NULL,
    outcome           text NOT NULL CHECK (outcome IN ('issued', 'not_placed', 'principal_mismatch',
                          'not_allowed', 'not_found', 'reconnect_needed', 'unavailable')),
    at                timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_connection_tokens_org_idx ON audit_connection_tokens (org_grn, at DESC, id DESC);
CREATE INDEX audit_connection_tokens_instance_idx ON audit_connection_tokens (instance_grn, at DESC, id DESC);

-- The connector's instances, and the default cluster's, reach the
-- route a token is asked for on.
UPDATE apps
SET machine_operations = array_append(machine_operations, 'POST /cluster-connection/v1alpha1/connections/token')
WHERE slug IN ('garam-bot-connector', 'garam-default-cluster')
  AND NOT ('POST /cluster-connection/v1alpha1/connections/token' = ANY (machine_operations));

-- An allow list names a bot a bots row holds or one a declaration
-- holds (ADR-0187), and migration 000143 keeps the two apart, so the
-- key to bots, which refused every declared bot, goes. The store checks
-- each bot as the list is set, and a bot gone since is listed no more.
ALTER TABLE connection_allowed_bots DROP CONSTRAINT connection_allowed_bots_bot_grn_fkey;
