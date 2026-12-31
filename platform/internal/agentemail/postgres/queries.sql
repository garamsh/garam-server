-- HoldConnecting has connectings run one after the other, so that no
-- two pass a limit at once.
-- name: HoldConnecting :exec
SELECT pg_advisory_xact_lock(hashtextextended('email domains', 0));

-- HoldName has what changes who has a name run one after the other.
-- name: HoldName :exec
SELECT pg_advisory_xact_lock(hashtextextended('email domain ' || @name::text, 0));

-- name: CountLive :one
SELECT count(*) FILTER (WHERE state <> 'ended') AS live,
    count(*) FILTER (WHERE state = 'pending') AS pending
FROM email_domains WHERE org_grn = $1;

-- name: CountAllPending :one
SELECT count(*) FROM email_domains WHERE state = 'pending';

-- name: InsertDomain :exec
INSERT INTO email_domains (id, org_grn, name, proof, receives, records, state, changes,
    created_at, next_look_at, made_at_service)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- MadeByGaram answers whether garam put the name at the service for a
-- row that has not been released.
-- name: MadeByGaram :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE name = $1 AND made_at_service);

-- name: GetDomain :one
SELECT * FROM email_domains WHERE id = $1 AND org_grn = $2;

-- name: DomainName :one
SELECT name FROM email_domains WHERE id = $1;

-- name: LockDomain :one
SELECT * FROM email_domains WHERE id = $1 FOR UPDATE;

-- name: ListDomains :many
SELECT * FROM email_domains WHERE org_grn = $1 ORDER BY created_at DESC, id;

-- name: DueDomains :many
SELECT * FROM email_domains WHERE state <> 'ended' AND next_look_at <= $1
ORDER BY next_look_at, id LIMIT $2;

-- name: PendingDomains :many
SELECT * FROM email_domains WHERE name = $1 AND state = 'pending' ORDER BY created_at, id;

-- name: HeldByOther :one
SELECT EXISTS (SELECT 1 FROM email_domains
    WHERE name = $1 AND id <> $2 AND state IN ('connected', 'doubted', 'stopped'));

-- name: UpdateDomain :exec
UPDATE email_domains SET state = $2, changes = $3, found = $4, next_look_at = $5, looked_at = $6,
    lost_since = $7, gone_since = $8, unanswered_since = $9, rival_id = $10, rival_since = $11
WHERE id = $1;

-- name: PressDomain :execrows
UPDATE email_domains SET pressed_at = @now
WHERE id = @id AND (pressed_at IS NULL OR pressed_at <= @since);

-- name: UnusedNames :many
SELECT name FROM email_domains GROUP BY name
HAVING bool_or(made_at_service) AND bool_and(state = 'ended');

-- name: NameUnused :one
SELECT coalesce(bool_or(made_at_service) AND bool_and(state = 'ended'), false)::boolean
FROM email_domains WHERE name = $1;

-- name: NameLive :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE name = $1 AND state <> 'ended');

-- name: ForgetMade :exec
UPDATE email_domains SET made_at_service = false WHERE name = $1;
