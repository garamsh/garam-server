-- name: ResolvesParticipant :one
SELECT (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = @org_grn AND m.user_grn = @who)
 OR EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = @org_grn AND a.grn = @who)
 OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = @org_grn AND b.grn = @who AND b.state = 'active')
)::boolean AS found;

-- name: ActiveRegisteredBot :one
SELECT EXISTS (
    SELECT 1 FROM registered_bots b
    WHERE b.org_grn = @org_grn AND b.grn = @who AND b.state = 'active'
)::boolean AS found;

-- name: ReportPresence :exec
INSERT INTO org_presence (org_grn, participant_grn, status, seen_at)
VALUES (@org_grn, @who, @status, @seen_at)
ON CONFLICT (org_grn, participant_grn)
DO UPDATE SET status = EXCLUDED.status, seen_at = EXCLUDED.seen_at
-- A write the floor refuses changes nothing: a report of the same status
-- needs the last one to be older than @same_before, and a change of
-- status older than @changed_before (ADR-0278 decision 1).
WHERE (org_presence.status = EXCLUDED.status AND org_presence.seen_at <= @same_before)
   OR (org_presence.status <> EXCLUDED.status AND org_presence.seen_at <= @changed_before);

-- name: ListPresence :many
-- Only a participant the organization still has: a member who left, a
-- bot that was deleted and a bot whose registration ended are not
-- listed, whatever they last reported.
SELECT p.participant_grn, p.status, p.seen_at FROM org_presence p
WHERE p.org_grn = @org_grn AND (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = p.org_grn AND m.user_grn = p.participant_grn)
 OR EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = p.org_grn AND a.grn = p.participant_grn)
 OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = p.org_grn AND b.grn = p.participant_grn AND b.state = 'active')
)
ORDER BY p.participant_grn;

-- name: InsertWorkItem :one
INSERT INTO org_work_items (org_grn, assignee_grn, given_by_grn, title, context, state)
VALUES (@org_grn, @assignee_grn, @given_by_grn, @title, @context, 'working')
RETURNING id, assignee_grn, given_by_grn, title, context, state, created_at, updated_at;

-- name: ListWorkItems :many
SELECT id, assignee_grn, given_by_grn, title, context, state, created_at, updated_at
FROM org_work_items
WHERE org_grn = @org_grn AND assignee_grn = @assignee
ORDER BY (state = 'done'), updated_at DESC, id
LIMIT @max;

-- name: GetWorkItem :one
SELECT id, assignee_grn, given_by_grn, title, context, state, created_at, updated_at
FROM org_work_items WHERE org_grn = @org_grn AND id = @id;

-- name: ChangeWorkItem :one
UPDATE org_work_items SET state = @state, updated_at = @updated_at
WHERE org_grn = @org_grn AND id = @id
RETURNING id, assignee_grn, given_by_grn, title, context, state, created_at, updated_at;
