-- name: CreateUser :exec
INSERT INTO users (grn, nickname, policies, preferences, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetUser :one
SELECT * FROM users WHERE grn = $1;

-- name: ListUsersByGRNs :many
SELECT * FROM users
WHERE grn = ANY(sqlc.arg('grns')::text[])
ORDER BY grn;

-- SearchUsersByGRNs answers the users among grns whose nickname
-- matches pattern or whose GRN matches id_pattern, case aside, ordered
-- by GRN. id_pattern is a LIKE pattern over the whole GRN that lib/grn
-- builds.
-- name: SearchUsersByGRNs :many
SELECT * FROM users
WHERE grn = ANY(sqlc.arg('grns')::text[])
  AND (nickname ILIKE sqlc.arg('pattern') OR grn ILIKE sqlc.arg('id_pattern'))
ORDER BY grn;

-- name: UpdateUser :one
UPDATE users SET
    nickname   = coalesce(sqlc.narg('nickname'), nickname),
    policies   = coalesce(sqlc.narg('policies')::text[], policies),
    -- A merge in the statement, not a read and a write: the row is locked
    -- while it runs, so a patch that names another field is not lost.
    preferences = CASE WHEN sqlc.narg('preferences')::jsonb IS NULL THEN preferences ELSE
        (preferences || (sqlc.narg('preferences')::jsonb - 'notifications' - 'cowork'))
        || jsonb_build_object('notifications',
            coalesce(preferences->'notifications', '{}'::jsonb)
            || coalesce(sqlc.narg('preferences')::jsonb->'notifications', '{}'::jsonb))
        -- Each organization a patch names keeps the lists the patch does
        -- not, and every other organization keeps its own (ADR-0429).
        || CASE WHEN sqlc.narg('preferences')::jsonb ? 'cowork' THEN jsonb_build_object('cowork',
            coalesce(preferences->'cowork', '{}'::jsonb)
            || coalesce((SELECT jsonb_object_agg(o.key, coalesce(preferences->'cowork'->o.key, '{}'::jsonb) || o.value)
                FROM jsonb_each(sqlc.narg('preferences')::jsonb->'cowork') o), '{}'::jsonb))
        ELSE '{}'::jsonb END
    END,
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: LockUserPages :exec
-- Takes the lock on the pages of every organization the user is in, and
-- of each that keeps the memory of a bot of theirs, in one order, before
-- the deletion takes a row: the memberships that go with the user take it
-- (cowork_keep_a_manager), after the user is marked for the policy feed,
-- and a page's list marks them the other way round. The memory goes with
-- the user too (bot_memory_clear), also where they left.
SELECT pg_advisory_xact_lock(hashtextextended(o.org_grn, 0))
FROM (SELECT m.org_grn FROM org_members m WHERE m.user_grn = @grn::text
      UNION
      SELECT b.org_grn FROM bot_memory_owners b WHERE b.owner_grn = @grn::text
      ORDER BY org_grn) o;

-- name: KeepOrg :exec
SELECT 1 FROM orgs WHERE grn = $1 FOR KEY SHARE;

-- name: HoldOpen :one
SELECT (deletion_requested_at IS NOT NULL)::boolean AS closing FROM users WHERE grn = $1 FOR SHARE;

-- name: DeleteUser :execrows
DELETE FROM users WHERE grn = $1;
