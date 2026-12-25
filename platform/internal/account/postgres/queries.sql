-- name: OrgsOf :many
SELECT org_grn FROM org_members WHERE user_grn = $1 ORDER BY org_grn;

-- How long the transaction waits for a lock before it is refused.
-- name: BoundLockWait :exec
SELECT set_config('lock_timeout', @wait::text, true);

-- The lock on the pages of each organization, as LockPages of the org
-- queries takes one's, in the order a user's deletion takes them.
-- name: LockOrgPages :exec
SELECT pg_advisory_xact_lock(hashtextextended(o.org_grn, 0))
FROM (SELECT unnest(@org_grns::text[]) AS org_grn ORDER BY org_grn) o;

-- name: LockOrgs :exec
SELECT 1 FROM orgs WHERE grn = ANY(@org_grns::text[]) ORDER BY grn FOR UPDATE;

-- name: LockUser :one
SELECT deletion_requested_at, deletion_due_at, deletion_started_at FROM users WHERE grn = $1 FOR UPDATE;

-- name: GetDeletion :one
SELECT deletion_requested_at, deletion_due_at, deletion_started_at FROM users WHERE grn = $1;

-- The organizations a person owns that no other owner is active in,
-- whether or not the person is suspended there.
-- name: OwnedAlone :many
SELECT o.grn, o.name
FROM org_members m JOIN orgs o ON o.grn = m.org_grn
WHERE m.user_grn = @user_grn AND m.role = 'owner'
  AND NOT EXISTS (SELECT 1 FROM org_members other
                  WHERE other.org_grn = m.org_grn AND other.user_grn <> m.user_grn
                    AND other.role = 'owner' AND other.suspended_at IS NULL)
ORDER BY o.grn;

-- name: CountConnectionsOf :one
SELECT count(*) FROM connections WHERE connected_by = $1;

-- name: RequestDeletion :one
UPDATE users SET deletion_requested_at = now(),
    deletion_due_at = now() + make_interval(secs => @wait_seconds::float8)
WHERE grn = @grn RETURNING deletion_requested_at, deletion_due_at;

-- name: SuspendMemberships :exec
UPDATE org_members m SET suspended_at = u.deletion_requested_at, suspended_by_deletion = true
FROM users u WHERE u.grn = $1 AND m.user_grn = u.grn AND m.suspended_at IS NULL;

-- name: EndSessionsOf :exec
DELETE FROM sessions WHERE user_grn = $1;

-- The sessions of devices. A browser's stay, the caller's among them.
-- name: EndDeviceSessionsOf :exec
DELETE FROM sessions WHERE user_grn = $1 AND kind = 'cli';

-- name: EndDeviceApprovalsOf :exec
DELETE FROM device_authorizations WHERE user_grn = @user_grn::text;

-- name: EndPreviewsOf :exec
DELETE FROM preview_sessions WHERE user_grn = $1;

-- name: EndConnectionFlowsOf :exec
DELETE FROM connection_flows WHERE user_grn = $1;

-- name: EndPresenceOf :exec
DELETE FROM presence_runners WHERE owner_grn = $1;

-- name: EndBotCredentialsOf :exec
DELETE FROM registered_bot_credentials c USING registered_bots b
WHERE b.grn = c.bot_grn AND b.owner_grn = $1;

-- name: ResumeMemberships :exec
UPDATE org_members SET suspended_at = NULL, suspended_by_deletion = false
WHERE user_grn = $1 AND suspended_by_deletion;

-- name: CancelDeletion :exec
UPDATE users SET deletion_requested_at = NULL, deletion_due_at = NULL WHERE grn = $1;

-- name: RecordDeletion :exec
INSERT INTO audit_account_events (subject_grn, change) VALUES ($1, $2);
