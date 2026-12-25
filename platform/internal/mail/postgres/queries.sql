-- The first record of an address stands: a later event about it
-- changes nothing.
-- name: Suppress :exec
INSERT INTO mail_suppressions (address_hash, reason, suppressed_at)
VALUES ($1, $2, $3)
ON CONFLICT (address_hash) DO NOTHING;

-- name: Suppressed :one
SELECT EXISTS (SELECT 1 FROM mail_suppressions WHERE address_hash = $1);

-- name: Allow :execrows
DELETE FROM mail_suppressions WHERE address_hash = $1;

-- name: RecordSignInAddress :exec
INSERT INTO sign_in_addresses (user_grn, address_hash, recorded_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_grn) DO UPDATE
SET address_hash = EXCLUDED.address_hash, recorded_at = EXCLUDED.recorded_at;

-- name: ForgetSignInAddress :exec
DELETE FROM sign_in_addresses WHERE user_grn = $1;

-- Serializes one organization's sends, so two requests never both read
-- a count one below the bound.
-- name: LockOrgSends :exec
SELECT pg_advisory_xact_lock(hashtextextended('invitation_mail_sends:' || sqlc.arg('org_grn')::text, 0));

-- name: PruneOrgSends :exec
DELETE FROM invitation_mail_sends WHERE org_grn = $1 AND sent_at <= $2;

-- name: CountOrgSends :one
SELECT count(*) FROM invitation_mail_sends WHERE org_grn = $1 AND sent_at > $2;

-- name: RecordOrgSend :exec
INSERT INTO invitation_mail_sends (org_grn, sent_at) VALUES ($1, $2);
