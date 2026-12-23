-- name: HoldErrandOwner :one
-- The person, held against another press of theirs.
SELECT grn FROM users WHERE grn = @owner_grn FOR NO KEY UPDATE;

-- name: HoldErrandMember :one
SELECT user_grn FROM org_members
WHERE org_grn = @org_grn AND user_grn = @owner_grn AND suspended_at IS NULL
FOR SHARE;

-- name: HoldErrandBot :one
-- A personal bot of the person, held against its deletion and its
-- switch. Its name is the one people read (garam ADR-0401).
SELECT coalesce(display_name, name)::text AS name, switched_off_at FROM personal_bots
WHERE grn = @bot_grn AND owner_grn = @owner_grn
FOR SHARE;

-- name: OrgHasErrands :one
SELECT errands FROM orgs WHERE grn = @org_grn;

-- name: GetErrand :one
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND id = @id;

-- name: HoldErrand :one
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND id = @id FOR UPDATE;

-- name: LiveErrands :many
SELECT * FROM cowork_errands WHERE node_id = ANY(@nodes::uuid[]) AND state <> 'over';

-- name: CountLiveErrands :one
SELECT count(*) FROM cowork_errands WHERE owner_grn = @owner_grn AND state <> 'over';

-- name: InsertErrand :exec
INSERT INTO cowork_errands (owner_grn, id, org_grn, node_id, bot_grn, bot_name)
VALUES (@owner_grn, @id, @org_grn, @node_id, @bot_grn, @bot_name);

-- name: EndErrand :execrows
UPDATE cowork_errands SET state = 'over', since = now(), over_why = @why::text
WHERE node_id = @node_id AND state <> 'over';

-- name: AwaitErrand :exec
-- An errand that waits for its bot's PC, again.
UPDATE cowork_errands SET state = 'waiting', since = now()
WHERE owner_grn = @owner_grn AND id = @id;

-- name: StopWaitingErrand :exec
-- An errand that waited too long, written as the clock has it.
UPDATE cowork_errands SET state = 'stopped', since = @since
WHERE owner_grn = @owner_grn AND id = @id AND state = 'waiting';
