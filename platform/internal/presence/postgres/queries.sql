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

-- name: ActiveRegisteredBots :many
SELECT b.grn FROM registered_bots b
WHERE b.org_grn = @org_grn AND b.grn = ANY(@bots::text[]) AND b.state = 'active';

-- name: MakeRunner :execrows
INSERT INTO presence_runners (runner, owner_grn, heard_at)
VALUES (@runner, @owner_grn, @now)
ON CONFLICT (runner) DO NOTHING;

-- name: LockRunner :one
-- Locks the row until the transaction ends and writes no new one, and
-- answers the revision it holds and when the runner was heard before.
SELECT revision, heard_at FROM presence_runners WHERE runner = @runner FOR UPDATE;

-- name: SaidOf :one
SELECT status, page FROM presence_states WHERE runner = @runner AND participant_grn = @who;

-- name: HearRunner :exec
-- A time that was taken before another report's and written after it
-- does not move the runner back.
UPDATE presence_runners SET heard_at = greatest(heard_at, @now) WHERE runner = @runner;

-- name: SetRunnerRevision :exec
UPDATE presence_runners SET revision = @revision WHERE runner = @runner;

-- name: EndOtherStates :many
UPDATE presence_states SET status = 'offline', since = @now, page = NULL
WHERE runner = @runner AND status <> 'offline' AND NOT participant_grn = ANY(@who::text[])
RETURNING org_grn;

-- name: AnnounceChange :exec
SELECT pg_notify(@channel::text, o.org) FROM unnest(@orgs::text[]) AS o(org);

-- name: DropOldRunners :exec
-- One that another report holds is left for the next.
DELETE FROM presence_runners WHERE runner IN (
    SELECT o.runner FROM presence_runners o
    WHERE o.owner_grn = @owner_grn AND o.heard_at < @before
    FOR UPDATE SKIP LOCKED
);

-- name: SweepRunners :exec
-- A few of anyone's, for those no report names again: the runner of a
-- bot that was deleted or of a PC that is gone.
DELETE FROM presence_runners WHERE runner IN (
    SELECT o.runner FROM presence_runners o
    WHERE o.heard_at < @before
    LIMIT 100
    FOR UPDATE SKIP LOCKED
);

-- name: ReviveStates :many
-- What a runner said before it fell silent holds from now, once it is
-- heard again.
UPDATE presence_states SET since = @now
WHERE runner = @runner AND status <> 'offline'
RETURNING org_grn;

-- name: KeepStates :many
-- A page is kept where it is of the participant's organization. A row
-- that says what is held already is not written.
INSERT INTO presence_states (runner, participant_grn, org_grn, status, since, page)
SELECT @runner, d.who, NULLIF(d.org, ''), d.status, @now, n.id
FROM (
    SELECT unnest(@who::text[]) AS who, unnest(@org::text[]) AS org,
           unnest(@status::text[]) AS status, unnest(@page::text[]) AS page
) d
LEFT JOIN cowork_nodes n ON n.id = NULLIF(d.page, '')::uuid AND n.org_grn = d.org
ON CONFLICT (runner, participant_grn) DO UPDATE
SET org_grn = EXCLUDED.org_grn, status = EXCLUDED.status, page = EXCLUDED.page,
    since = CASE WHEN presence_states.status = EXCLUDED.status THEN presence_states.since ELSE EXCLUDED.since END
WHERE (presence_states.org_grn, presence_states.status, presence_states.page)
      IS DISTINCT FROM (EXCLUDED.org_grn, EXCLUDED.status, EXCLUDED.page)
RETURNING org_grn;

-- name: ListSaid :many
-- Only of a participant the organization still
-- has: a member who left, a bot that was deleted and a bot whose
-- registration ended are not listed, whatever was last said of them.
SELECT s.participant_grn, s.status, s.since, s.page, r.heard_at
FROM presence_states s JOIN presence_runners r ON r.runner = s.runner
WHERE s.org_grn = @org_grn::text AND (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = s.org_grn AND m.user_grn = s.participant_grn)
 OR EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = s.org_grn AND a.grn = s.participant_grn)
 OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = s.org_grn AND b.grn = s.participant_grn AND b.state = 'active')
);

-- name: ListSaidOfOwnBots :many
SELECT s.participant_grn, s.status, s.since, s.page, r.heard_at
FROM presence_states s JOIN presence_runners r ON r.runner = s.runner
WHERE s.org_grn IS NULL AND s.participant_grn = ANY(@bots::text[]);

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
