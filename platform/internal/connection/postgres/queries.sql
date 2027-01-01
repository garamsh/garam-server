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
DELETE FROM connections
WHERE org_grn = @org_grn AND name = @name
RETURNING org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called;

-- name: TakeConnectionsOf :many
DELETE FROM connections
WHERE connected_by = @user_grn
RETURNING org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called;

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
SELECT DISTINCT provider, called FROM connections;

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

-- The connections of a bot's organization whose list has the bot, and
-- what it was given of each, by name.
-- name: ListBotConnections :many
SELECT c.name, c.provider, c.status, c.account, c.called, b.value
FROM connections c
LEFT JOIN connection_bots b ON b.org_grn = c.org_grn AND b.name = c.name AND b.bot_grn = @bot_grn::text
WHERE c.org_grn = @org_grn
  AND (c.allow_all_bots OR EXISTS (SELECT 1 FROM connection_allowed_bots a
                                   WHERE a.org_grn = c.org_grn AND a.name = c.name AND a.bot_grn = @bot_grn::text))
ORDER BY c.name;

-- Every bot given a connection of the organization, of those a bots
-- row, a live Bot declaration or an active registration still holds.
-- name: ListGivenBots :many
SELECT g.name, g.bot_grn, g.value
FROM connection_bots g
WHERE g.org_grn = @org_grn
  AND (EXISTS (SELECT 1 FROM bots b WHERE b.grn = g.bot_grn AND b.org_grn = g.org_grn)
       OR EXISTS (SELECT 1 FROM placed_bots p
                  WHERE p.grn = g.bot_grn AND p.id = grn_id(g.bot_grn) AND p.org_grn = g.org_grn)
       OR EXISTS (SELECT 1 FROM registered_bots r
                  WHERE r.grn = g.bot_grn AND r.org_grn = g.org_grn AND r.state = 'active'))
ORDER BY g.name, g.bot_grn;

-- name: IsBotGiven :one
SELECT EXISTS (SELECT 1 FROM connection_bots
    WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn);

-- Held until the transaction ends, so that two connections of one
-- service are not given to a bot at once.
-- name: LockBotConnections :exec
SELECT pg_advisory_xact_lock(hashtextextended('connection_bots ' || @bot_grn::text, 0));

-- name: PutBotConnection :exec
INSERT INTO connection_bots (org_grn, name, bot_grn, value, set_by)
VALUES (@org_grn, @name, @bot_grn, @value, @set_by)
ON CONFLICT (org_grn, name, bot_grn) DO UPDATE
SET value = excluded.value, set_by = excluded.set_by, set_at = now()
WHERE connection_bots.value <> excluded.value;

-- name: DeleteBotConnection :exec
DELETE FROM connection_bots WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn;

-- Takes the connection from the bots its list no longer has.
-- name: DeleteBotsOffTheList :exec
DELETE FROM connection_bots b
WHERE b.org_grn = @org_grn AND b.name = @name AND NOT b.bot_grn = ANY(@listed::text[]);

-- The owner of the bot's active registration with the organization,
-- where it has one.
-- name: RegistrationOwner :one
SELECT owner_grn FROM registered_bots WHERE grn = @bot_grn AND org_grn = @org_grn::text AND state = 'active';

-- An active member, held until the transaction ends so that a
-- suspension or removal waits for what names them.
-- name: LockActiveMember :one
SELECT u.nickname FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = @user_grn AND m.suspended_at IS NULL
FOR SHARE OF m;

-- name: GetMemberNickname :one
SELECT u.nickname FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = @user_grn AND m.suspended_at IS NULL;
