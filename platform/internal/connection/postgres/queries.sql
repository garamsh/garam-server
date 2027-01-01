-- An organization's app connections (ADR 0342): every token, client
-- secret and verifier here is sealed and bound to its row.

-- name: DeleteLapsedConnectionFlows :exec
DELETE FROM connection_flows
WHERE org_grn = @org_grn AND expires_at <= now();

-- name: CountConnectionFlows :one
SELECT count(*) FROM connection_flows
WHERE org_grn = @org_grn;

-- name: InsertConnectionFlow :exec
INSERT INTO connection_flows (state_hash, org_grn, name, provider, scopes, user_grn,
    sealed_verifier, client_id, sealed_client_secret, expires_at)
VALUES (@state_hash, @org_grn, @name, @provider, @scopes, @user_grn,
    @sealed_verifier, sqlc.narg('client_id'), sqlc.narg('sealed_client_secret'), @expires_at);

-- The live flow the hash names that user started, spent.
-- name: TakeConnectionFlow :one
DELETE FROM connection_flows
WHERE state_hash = @state_hash AND user_grn = @user_grn AND expires_at > now()
RETURNING org_grn, name, provider, scopes, user_grn, sealed_verifier, client_id,
    sealed_client_secret, expires_at;

-- name: GetConnection :one
SELECT org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called
FROM connections
WHERE org_grn = @org_grn AND name = @name;

-- name: LockConnection :one
SELECT org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called
FROM connections
WHERE org_grn = @org_grn AND name = @name
FOR UPDATE;

-- name: ListConnections :many
SELECT name, provider, scopes, connected_by, connected_at, status, allow_all_bots, account, number, called
FROM connections
WHERE org_grn = @org_grn
ORDER BY name;

-- name: CountConnections :one
SELECT count(*) FROM connections
WHERE org_grn = @org_grn;

-- name: UpsertConnection :exec
INSERT INTO connections (org_grn, name, provider, scopes, connected_by, connected_at, status,
    client_id, sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token,
    account, called)
VALUES (@org_grn, @name, @provider, @scopes, @connected_by, @connected_at, 'connected',
    sqlc.narg('client_id'), sqlc.narg('sealed_client_secret'), @sealed_access_token,
    sqlc.narg('access_expires_at'), sqlc.narg('sealed_refresh_token'), sqlc.narg('account'), @called)
ON CONFLICT (org_grn, name) DO UPDATE
SET scopes = EXCLUDED.scopes, connected_by = EXCLUDED.connected_by,
    connected_at = EXCLUDED.connected_at, status = 'connected',
    client_id = EXCLUDED.client_id, sealed_client_secret = EXCLUDED.sealed_client_secret,
    sealed_access_token = EXCLUDED.sealed_access_token,
    access_expires_at = EXCLUDED.access_expires_at,
    sealed_refresh_token = EXCLUDED.sealed_refresh_token, account = EXCLUDED.account,
    called = EXCLUDED.called, number = nextval('connection_numbers'), updated_at = now();

-- name: UpdateConnectionTokens :exec
UPDATE connections
SET sealed_access_token = @sealed_access_token, access_expires_at = sqlc.narg('access_expires_at'),
    sealed_refresh_token = sqlc.narg('sealed_refresh_token'), updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: MarkConnectionReconnectNeeded :exec
UPDATE connections
SET status = 'reconnect_needed', updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteConnection :one
DELETE FROM connections c
WHERE c.org_grn = @org_grn AND c.name = @name
RETURNING c.org_grn, c.name, c.provider, c.scopes, c.connected_by, c.connected_at, c.status, c.client_id,
    c.sealed_client_secret, c.sealed_access_token, c.access_expires_at, c.sealed_refresh_token, c.allow_all_bots,
    c.account, c.number, c.called,
    -- The workspace's row goes in the same statement, and is read as it was.
    COALESCE((SELECT w.team_id FROM slack_workspaces w
              WHERE w.org_grn = c.org_grn AND w.name = c.name), '')::text AS workspace;

-- name: TakeConnectionsOf :many
DELETE FROM connections c
WHERE c.connected_by = @user_grn
RETURNING c.org_grn, c.name, c.provider, c.scopes, c.connected_by, c.connected_at, c.status, c.client_id,
    c.sealed_client_secret, c.sealed_access_token, c.access_expires_at, c.sealed_refresh_token, c.allow_all_bots,
    c.account, c.number, c.called,
    -- The workspace's row goes in the same statement, and is read as it was.
    COALESCE((SELECT w.team_id FROM slack_workspaces w
              WHERE w.org_grn = c.org_grn AND w.name = c.name), '')::text AS workspace;

-- name: LockOrgsWithConnections :exec
-- LockPages in internal/org for every organization that has a
-- connection, in the order a user's deletion takes them.
SELECT pg_advisory_xact_lock(hashtextextended(o.org_grn, 0))
FROM (SELECT DISTINCT org_grn FROM connections ORDER BY org_grn) o;

-- name: BoundLockWait :exec
SELECT set_config('lock_timeout', @wait::text, true);

-- name: TakeEveryConnection :many
DELETE FROM connections RETURNING org_grn, name;

-- name: SetConnectionAllowAll :execrows
UPDATE connections
SET allow_all_bots = @allow_all_bots, updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteConnectionAllowedBots :exec
DELETE FROM connection_allowed_bots
WHERE org_grn = @org_grn AND name = @name;

-- name: InsertConnectionAllowedBot :exec
INSERT INTO connection_allowed_bots (org_grn, name, bot_grn)
VALUES (@org_grn, @name, @bot_grn);

-- The bots the organization's allow lists name that a bots row, a
-- live Bot declaration on one of its records or an active registration
-- with it still holds (garam ADR-0346).
-- name: ListConnectionAllowedBots :many
SELECT a.name, a.bot_grn
FROM connection_allowed_bots a
WHERE a.org_grn = @org_grn
  AND (EXISTS (SELECT 1 FROM bots b WHERE b.grn = a.bot_grn AND b.org_grn = a.org_grn)
       OR EXISTS (SELECT 1 FROM placed_bots p
                  WHERE p.grn = a.bot_grn AND p.id = grn_id(a.bot_grn) AND p.org_grn = a.org_grn)
       OR EXISTS (SELECT 1 FROM registered_bots r
                  WHERE r.grn = a.bot_grn AND r.org_grn = a.org_grn AND r.state = 'active'))
ORDER BY a.name, a.bot_grn;

-- Whether a bots row of the organization, a live Bot declaration on one
-- of its records or an active registration with it holds the bot.
-- name: OrgHoldsBot :one
SELECT (EXISTS (SELECT 1 FROM bots WHERE grn = @bot_grn::text AND org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM placed_bots p
               WHERE p.grn = @bot_grn::text AND p.id = grn_id(@bot_grn::text) AND p.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM registered_bots r
               WHERE r.grn = @bot_grn::text AND r.org_grn = @org_grn::text AND r.state = 'active'))::boolean AS held;

-- name: InsertConnectionEvent :exec
INSERT INTO org_changes (org_grn, event, kind, item, actor_kind, actor_grn)
VALUES (@org_grn, @event::text, 'connectors', @connection::text,
    CASE WHEN sqlc.narg('actor')::text IS NULL THEN 'garam' ELSE 'person' END, sqlc.narg('actor')::text);

-- The record's organization, and whether a live declaration places the
-- bot declared as @bot_id on it.
-- name: GetTokenPlacement :one
SELECT i.org_grn,
       EXISTS (SELECT 1 FROM placed_bots p
               WHERE p.id = @bot_id AND p.instance_grn = i.grn) AS placed
FROM instances i
WHERE i.grn = @instance_grn;

-- name: InsertConnectionTokenEvent :exec
INSERT INTO audit_connection_tokens (org_grn, instance_grn, bot_grn, sandbox_namespace, sandbox_name,
    sandbox_uid, connection, outcome)
VALUES (@org_grn, sqlc.narg('instance_grn'), @bot_grn, sqlc.narg('sandbox_namespace'), sqlc.narg('sandbox_name'),
    sqlc.narg('sandbox_uid'), @connection, @outcome);

-- name: ListConnectionForms :many
SELECT DISTINCT c.provider, c.called, (w.team_id IS NOT NULL)::boolean AS slack_app
FROM connections c
LEFT JOIN slack_workspaces w ON w.org_grn = c.org_grn AND w.name = c.name;

-- name: GetConnectionTools :one
SELECT tools, read_at FROM connection_tools
WHERE org_grn = @org_grn AND name = @name;

-- What a connection listed as it was connected before is dropped.
-- name: DeleteConnectionTools :exec
DELETE FROM connection_tools
WHERE org_grn = @org_grn AND name = @name;

-- One replica reads a list at a time: the claim is taken where the list
-- is older than asked and nobody claimed it lately.
-- name: ClaimConnectionTools :execrows
INSERT INTO connection_tools (org_grn, name, claimed_at)
VALUES (@org_grn, @name, @now::timestamptz)
ON CONFLICT (org_grn, name) DO UPDATE
SET claimed_at = EXCLUDED.claimed_at
WHERE (connection_tools.read_at IS NULL OR connection_tools.read_at < @since::timestamptz)
  AND (connection_tools.claimed_at IS NULL OR connection_tools.claimed_at < @claimed_before::timestamptz);

-- name: PutConnectionTools :exec
UPDATE connection_tools t
SET tools = @tools, read_at = @read_at::timestamptz, claimed_at = NULL
FROM connections c
WHERE t.org_grn = @org_grn AND t.name = @name
  AND c.org_grn = t.org_grn AND c.name = t.name AND c.number = @number;

-- name: ReleaseConnectionTools :exec
UPDATE connection_tools SET claimed_at = @released_to::timestamptz
WHERE org_grn = @org_grn AND name = @name AND claimed_at = @claimed::timestamptz;
