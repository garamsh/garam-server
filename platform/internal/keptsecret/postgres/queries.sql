-- When a secret kept now is gone. now() is the transaction's, so it
-- counts from the created_at the row is given.
-- name: Expiry :one
SELECT least(now() + make_interval(secs => @longest_seconds),
    sqlc.narg(until)::timestamptz)::timestamptz AS expires_at;

-- name: Keep :one
INSERT INTO kept_secrets (id, org_grn, for_grn, bot_grn, operation, of_grn,
    answer, key_version, expires_at)
VALUES (@id, @org_grn, @for_grn, @bot_grn, @operation, @of_grn, @answer,
    @key_version, @expires_at)
RETURNING created_at;

-- name: Waiting :many
SELECT id, bot_grn, operation, of_grn, created_at, expires_at
FROM kept_secrets
WHERE org_grn = @org_grn AND for_grn = @for_grn AND expires_at > now()
ORDER BY created_at DESC, id;

-- name: Find :one
SELECT id, bot_grn, operation, of_grn, created_at, expires_at
FROM kept_secrets
WHERE id = @id AND org_grn = @org_grn AND for_grn = @for_grn
  AND expires_at > now();

-- name: Open :one
SELECT operation, of_grn, expires_at, answer, key_version
FROM kept_secrets
WHERE id = @id AND org_grn = @org_grn AND for_grn = @for_grn
  AND expires_at > now();

-- Of two that take one at once, one deletes it.
-- name: Take :one
DELETE FROM kept_secrets
WHERE id = @id AND org_grn = @org_grn AND for_grn = @for_grn
  AND expires_at > now()
RETURNING operation, of_grn, expires_at, answer, key_version;

-- name: Forget :exec
DELETE FROM kept_secrets WHERE expires_at <= now();
