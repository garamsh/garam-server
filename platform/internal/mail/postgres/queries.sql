-- The first record of an address stands: a later event about it
-- changes nothing.
-- name: Suppress :exec
INSERT INTO mail_suppressions (address_hash, reason, suppressed_at)
VALUES ($1, $2, $3)
ON CONFLICT (address_hash) DO NOTHING;

-- name: Suppressed :one
SELECT EXISTS (SELECT 1 FROM mail_suppressions WHERE address_hash = $1);
