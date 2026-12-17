-- name: HoldMembership :one
SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @user_grn FOR UPDATE;

-- name: CountAsked :one
SELECT count(*)::int FROM bot_creation_requests
WHERE org_grn = @org_grn AND person_grn = @person_grn AND state = 'asked' AND expires_at > now();

-- name: InsertBotCreationRequest :one
INSERT INTO bot_creation_requests (org_grn, person_grn, requested_by, name, soul, state)
VALUES (@org_grn, @person_grn, @requested_by, @name, @soul, 'asked')
RETURNING id;

-- name: GetBotCreationRequest :one
SELECT sqlc.embed(r), COALESCE(p.nickname, '') AS person_name, COALESCE(a.nickname, '') AS requested_by_name
FROM bot_creation_requests r
LEFT JOIN users p ON p.grn = r.person_grn
LEFT JOIN users a ON a.grn = r.requested_by
WHERE r.id = @id;

-- name: LockBotCreationRequest :one
SELECT org_grn, person_grn, name, state, expires_at FROM bot_creation_requests WHERE id = @id FOR UPDATE;

-- name: ListBotCreationRequestsByOrg :many
SELECT sqlc.embed(r), COALESCE(p.nickname, '') AS person_name, COALESCE(a.nickname, '') AS requested_by_name
FROM bot_creation_requests r
LEFT JOIN users p ON p.grn = r.person_grn
LEFT JOIN users a ON a.grn = r.requested_by
WHERE r.org_grn = @org_grn
ORDER BY r.created_at DESC, r.id
LIMIT @max;

-- name: ListBotCreationRequestsByPerson :many
SELECT sqlc.embed(r), COALESCE(p.nickname, '') AS person_name, COALESCE(a.nickname, '') AS requested_by_name
FROM bot_creation_requests r
LEFT JOIN users p ON p.grn = r.person_grn
LEFT JOIN users a ON a.grn = r.requested_by
WHERE r.person_grn = @person_grn
  AND EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = r.org_grn AND m.user_grn = r.person_grn)
ORDER BY r.created_at DESC, r.id
LIMIT @max;

-- name: DecideBotCreationRequest :exec
UPDATE bot_creation_requests
SET state = @state, bot_grn = sqlc.narg('bot_grn'), decided_at = now()
WHERE id = @id;

-- The bot an acceptance creates belongs to the organization, with an
-- execution of its own in a lineage holding no credential, which is
-- how every bot garam creates is born (ADR-0080), so its keys are
-- issued to it alone.
-- name: CreateRequestedBot :exec
INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at, name)
VALUES (@grn, @org_grn, 'pending', 'unknown', now(), now(), @name);

-- name: CreateRequestedBotExecution :exec
INSERT INTO bot_executions (bot_grn, lineage, updated_at) VALUES (@bot_grn, @lineage, now());
