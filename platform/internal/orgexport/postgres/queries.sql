-- HoldOwner answers a row where who is an owner of the organization who
-- is not suspended, and holds them one until the transaction ends.
-- name: HoldOwner :one
SELECT role FROM org_members
WHERE org_grn = @org_grn AND user_grn = @user_grn AND role = 'owner' AND suspended_at IS NULL
FOR SHARE;

-- name: Insert :one
INSERT INTO org_exports (id, org_grn, asked_by, weight) VALUES (@id, @org_grn, @asked_by, @weight)
RETURNING asked_at;

-- name: List :many
SELECT id, asked_by, state, asked_at, ready_at, ended_at, size, passed
FROM org_exports WHERE org_grn = @org_grn
ORDER BY asked_at DESC, id DESC LIMIT @most;

-- name: End :execrows
UPDATE org_exports SET state = @next::text
WHERE org_grn = @org_grn AND id = @id AND state = @now::text;

-- Next is the export to make: the smallest organization's, and before it
-- the one that waited longest past the time given. A row another process
-- is taking is passed over.
-- name: Next :one
SELECT id, org_grn, asked_by, try, (holder IS NOT NULL)::boolean AS stopped, failures
FROM org_exports
WHERE state = 'preparing' AND (held_until IS NULL OR held_until <= clock_timestamp())
ORDER BY (asked_at > clock_timestamp() - make_interval(secs => sqlc.arg('patience_seconds')::float8)),
    CASE WHEN asked_at > clock_timestamp() - make_interval(secs => sqlc.arg('patience_seconds')::float8) THEN weight ELSE 0 END,
    asked_at, id
LIMIT 1
FOR NO KEY UPDATE SKIP LOCKED;

-- name: Fail :exec
UPDATE org_exports SET state = 'failed', failures = @failures WHERE id = @id;

-- name: Take :one
UPDATE org_exports SET try = try + 1, failures = @failures, passed = 0, holder = @holder::uuid,
    held_until = clock_timestamp() + make_interval(secs => sqlc.arg('lease_seconds')::float8),
    file_key = @file_key::bytea, key_version = @key_version::int
WHERE id = @id
RETURNING try;

-- name: ClearPieces :exec
DELETE FROM org_export_pieces WHERE export_id = @export_id;

-- name: Renew :execrows
UPDATE org_exports SET held_until = clock_timestamp() + make_interval(secs => sqlc.arg('lease_seconds')::float8)
WHERE id = @id AND holder = @holder::uuid;

-- Release gives the export back. The one who had it is not counted as
-- stopped.
-- name: Release :execrows
UPDATE org_exports SET holder = NULL, held_until = NULL, failures = failures + sqlc.arg('failed')::int
WHERE id = @id AND holder = @holder::uuid;

-- name: Held :one
SELECT EXISTS (SELECT 1 FROM org_exports WHERE id = @id AND holder = @holder::uuid);

-- NamePiece says that the piece before is stored, and names the object
-- of the next while the export is still the caller's. A piece is named
-- again only where the call that named it was not answered, and nothing
-- was stored under the name before.
-- name: NamePiece :execrows
WITH mine AS (
    SELECT id FROM org_exports WHERE id = @export_id AND holder = @holder::uuid FOR SHARE
), stored AS (
    UPDATE org_export_pieces p SET writing_until = NULL FROM mine
    WHERE p.export_id = mine.id AND p.number < @number::int AND p.writing_until IS NOT NULL
)
INSERT INTO org_export_pieces (export_id, number, object_id, writing_until)
SELECT id, @number::int, @object_id::uuid, clock_timestamp() + make_interval(secs => sqlc.arg('hold_seconds')::float8) FROM mine
ON CONFLICT (export_id, number) DO UPDATE SET object_id = excluded.object_id, writing_until = excluded.writing_until;

-- LockOpen holds what an export's organization has preparing and ready,
-- in the order in which an owner who left ends them.
-- name: LockOpen :exec
SELECT id FROM org_exports
WHERE org_grn = (SELECT e.org_grn FROM org_exports e WHERE e.id = @id) AND state IN ('preparing', 'ready')
ORDER BY id FOR NO KEY UPDATE;

-- name: LockHeld :one
SELECT org_grn FROM org_exports WHERE id = @id AND holder = @holder::uuid FOR NO KEY UPDATE;

-- name: CountPieces :one
SELECT count(*)::int FROM org_export_pieces WHERE export_id = @export_id;

-- name: PiecesStored :exec
UPDATE org_export_pieces SET writing_until = NULL WHERE export_id = @export_id AND writing_until IS NOT NULL;

-- name: DeleteReady :exec
UPDATE org_exports SET state = 'deleted' WHERE org_grn = @org_grn AND state = 'ready';

-- name: Ready :exec
UPDATE org_exports SET state = 'ready', ready_at = clock_timestamp(), size = @size::bigint, passed = @passed,
    holder = NULL, held_until = NULL
WHERE id = @id;

-- name: Pass :exec
INSERT INTO org_export_passed (export_id, kind, item_id)
SELECT @export_id::uuid, unnest(@kinds::text[]), unnest(@item_ids::text[])
ON CONFLICT DO NOTHING;

-- name: ListPassed :many
SELECT p.kind, p.item_id FROM org_export_passed p JOIN org_exports e ON e.id = p.export_id
WHERE e.org_grn = @org_grn AND e.id = @export_id
ORDER BY p.kind, p.item_id;

-- name: File :one
SELECT asked_by, try, size::bigint AS size, file_key::bytea AS file_key, key_version::int AS key_version
FROM org_exports WHERE org_grn = @org_grn AND id = @id AND state = 'ready';

-- name: Pieces :many
SELECT object_id FROM org_export_pieces WHERE export_id = @export_id ORDER BY number;

-- name: Lapse :execrows
UPDATE org_exports SET state = CASE state WHEN 'ready' THEN 'deleted' ELSE 'failed' END
WHERE state = 'ready' AND ready_at <= clock_timestamp() - make_interval(secs => sqlc.arg('keep_seconds')::float8)
   OR state = 'preparing' AND (held_until IS NULL OR held_until <= clock_timestamp())
      AND asked_at <= clock_timestamp() - make_interval(secs => sqlc.arg('give_up_seconds')::float8);

-- name: DueObjects :many
SELECT object_id FROM org_export_object_deletions
WHERE due_from <= clock_timestamp() AND object_id > @after::uuid
ORDER BY object_id LIMIT @most;

-- name: ObjectsDeleted :exec
DELETE FROM org_export_object_deletions WHERE object_id = ANY(@object_ids::uuid[]);

-- What an organization's own file has of its connections, a page at a
-- time: each row as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).
-- No secret, and no client's ID, is among them. `bots` are those the
-- connection is allowed to and `given` those that have it.
-- name: ExportConnections :many
SELECT c.name AS key, json_build_object('name', c.name, 'provider', c.provider, 'scopes', c.scopes, 'account', c.account, 'connectedBy', c.connected_by,
    'connectedAt', c.connected_at, 'status', c.status, 'allBots', c.allow_all_bots, 'createdAt', c.created_at, 'updatedAt', c.updated_at,
    'bots', ARRAY(SELECT b.bot_grn FROM connection_allowed_bots b WHERE b.org_grn = c.org_grn AND b.name = c.name ORDER BY b.bot_grn),
    'given', (SELECT coalesce(json_agg(json_strip_nulls(json_build_object('bot', g.bot_grn, 'value', g.value, 'setBy', g.set_by,
            'setAt', g.set_at)) ORDER BY g.bot_grn), '[]'::json)
        FROM connection_bots g WHERE g.org_grn = c.org_grn AND g.name = c.name)) AS value
FROM connections c
WHERE c.org_grn = @org_grn AND c.name > @after::text
ORDER BY c.name LIMIT @most;
