-- name: ListSpaceKeys :many
SELECT version, wrapped FROM cowork_space_keys WHERE owner_grn = @owner_grn::text;

-- name: LockSpaceKey :one
-- The key an owner's writes seal under, held until the transaction ends
-- so that it is not deleted under what the transaction writes.
SELECT version, wrapped FROM cowork_space_keys WHERE owner_grn = @owner_grn::text
ORDER BY version DESC LIMIT 1 FOR KEY SHARE;

-- name: InsertSpaceKey :execrows
INSERT INTO cowork_space_keys (org_grn, user_grn, version, wrapped)
VALUES (sqlc.narg('org_grn'), sqlc.narg('user_grn'), @version, @wrapped)
ON CONFLICT (owner_grn, version) DO NOTHING;

-- name: OrgsWithoutSpaceKey :many
SELECT o.grn FROM orgs o WHERE NOT EXISTS (SELECT 1 FROM cowork_space_keys k WHERE k.owner_grn = o.grn) ORDER BY o.grn;

-- name: AllSpaceKeys :many
-- Every version of every owner's key, an owner's latest first.
SELECT owner_grn, (user_grn IS NOT NULL)::boolean AS person, version, wrapped, emptied_at
FROM cowork_space_keys ORDER BY owner_grn, version DESC;

-- name: RewrapSpaceKey :execrows
UPDATE cowork_space_keys SET wrapped = @wrapped WHERE owner_grn = @owner_grn::text AND version = @version AND wrapped = @was;

-- name: MarkSpaceKeyEmptied :exec
-- When no row was left under the version, unset where one is.
UPDATE cowork_space_keys
SET emptied_at = CASE WHEN @empty::boolean THEN coalesce(emptied_at, now()) END
WHERE owner_grn = @owner_grn::text AND version = @version AND (emptied_at IS NULL) = @empty::boolean;

-- name: LockEmptiedSpaceKey :one
-- A version no row was under for at least @keep_seconds, held against
-- the writers that hold it.
SELECT version FROM cowork_space_keys
WHERE owner_grn = @owner_grn::text AND version = @version AND emptied_at <= now() - make_interval(secs => @keep_seconds::double precision)
FOR UPDATE;

-- name: DeleteSpaceKey :exec
DELETE FROM cowork_space_keys WHERE owner_grn = @owner_grn::text AND version = @version;
