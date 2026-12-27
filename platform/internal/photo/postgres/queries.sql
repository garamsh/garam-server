-- name: Reserve :exec
INSERT INTO user_photos (id, clear_at)
VALUES ($1, clock_timestamp() + make_interval(secs => sqlc.arg('seconds')::float8));

-- Bound keeps a change from waiting long for another of the same person.
-- name: Bound :exec
SELECT set_config('lock_timeout', '5s', true);

-- Hold keeps two changes of one person's photo in turn.
-- name: Hold :one
SELECT grn FROM users WHERE grn = $1 FOR NO KEY UPDATE;

-- Detach makes the photo of a person nobody's, to be cleared at once.
-- name: Detach :exec
UPDATE user_photos SET user_grn = NULL, clear_at = NULL, photo_key = NULL, key_version = NULL
WHERE user_grn = sqlc.arg('user_grn')::text;

-- name: Attach :execrows
UPDATE user_photos SET user_grn = sqlc.arg('user_grn')::text, clear_at = NULL,
    photo_key = sqlc.arg('photo_key')::bytea, key_version = sqlc.arg('key_version')::int, size = sqlc.arg('size')::int
WHERE id = sqlc.arg('id') AND user_grn IS NULL AND clear_at > clock_timestamp();

-- name: PhotosOf :many
SELECT user_grn::text AS user_grn, id FROM user_photos
WHERE user_grn = ANY(sqlc.arg('users')::text[]);

-- Readable is one answer whether the photo is absent or another's. The
-- reader's membership stands; the owner's may be suspended, as the member
-- list still names them.
-- name: Readable :one
SELECT p.user_grn::text AS user_grn, p.photo_key, p.key_version::int AS key_version, p.size::int AS size
FROM user_photos p
WHERE p.id = sqlc.arg('id') AND p.user_grn IS NOT NULL
      AND (p.user_grn = sqlc.arg('reader')::text OR EXISTS (
          SELECT 1 FROM org_members mine
          JOIN org_members theirs ON theirs.org_grn = mine.org_grn
          WHERE mine.user_grn = sqlc.arg('reader')::text AND mine.suspended_at IS NULL
            AND theirs.user_grn = p.user_grn));

-- name: Cleared :many
SELECT id FROM user_photos
WHERE user_grn IS NULL AND (clear_at IS NULL OR clear_at <= clock_timestamp())
      AND id > sqlc.arg('after')::text
ORDER BY id
LIMIT sqlc.arg('most')::int;

-- name: Forget :exec
DELETE FROM user_photos WHERE id = ANY(sqlc.arg('ids')::text[]) AND user_grn IS NULL;
