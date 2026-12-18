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
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots
FROM connections
WHERE org_grn = @org_grn AND name = @name;

-- name: LockConnection :one
SELECT org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots
FROM connections
WHERE org_grn = @org_grn AND name = @name
FOR UPDATE;

-- name: ListConnections :many
SELECT name, provider, scopes, connected_by, connected_at, status, allow_all_bots
FROM connections
WHERE org_grn = @org_grn
ORDER BY name;

-- name: CountConnections :one
SELECT count(*) FROM connections
WHERE org_grn = @org_grn;

-- name: UpsertConnection :exec
INSERT INTO connections (org_grn, name, provider, scopes, connected_by, connected_at, status,
    client_id, sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token)
VALUES (@org_grn, @name, @provider, @scopes, @connected_by, @connected_at, 'connected',
    sqlc.narg('client_id'), sqlc.narg('sealed_client_secret'), @sealed_access_token,
    sqlc.narg('access_expires_at'), sqlc.narg('sealed_refresh_token'))
ON CONFLICT (org_grn, name) DO UPDATE
SET scopes = EXCLUDED.scopes, connected_by = EXCLUDED.connected_by,
    connected_at = EXCLUDED.connected_at, status = 'connected',
    client_id = EXCLUDED.client_id, sealed_client_secret = EXCLUDED.sealed_client_secret,
    sealed_access_token = EXCLUDED.sealed_access_token,
    access_expires_at = EXCLUDED.access_expires_at,
    sealed_refresh_token = EXCLUDED.sealed_refresh_token, updated_at = now();

-- name: UpdateConnectionTokens :exec
UPDATE connections
SET sealed_access_token = @sealed_access_token, access_expires_at = sqlc.narg('access_expires_at'),
    sealed_refresh_token = sqlc.narg('sealed_refresh_token'), updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: MarkConnectionReconnectNeeded :exec
UPDATE connections
SET status = 'reconnect_needed', updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteConnection :execrows
DELETE FROM connections
WHERE org_grn = @org_grn AND name = @name;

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

-- name: ListConnectionAllowedBots :many
SELECT name, bot_grn
FROM connection_allowed_bots
WHERE org_grn = @org_grn
ORDER BY name, bot_grn;

-- name: InsertConnectionEvent :exec
INSERT INTO audit_connection_events (org_grn, connection, event, actor)
VALUES (@org_grn, @connection, @event, sqlc.narg('actor'));
