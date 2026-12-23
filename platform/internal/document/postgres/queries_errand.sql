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
UPDATE cowork_errands
SET state = 'waiting', since = now(), session_id = NULL, run_key = NULL, heard_at = NULL, stopped_why = NULL
WHERE owner_grn = @owner_grn AND id = @id;

-- name: HoldErrandSession :one
-- The session a run is taken in, held against its end.
SELECT id FROM sessions WHERE id = @id AND user_grn = @owner_grn FOR KEY SHARE;

-- name: ErrandBotPC :one
SELECT pc FROM personal_bots WHERE grn = @bot_grn AND owner_grn = @owner_grn;

-- name: LastErrandConversation :one
-- The conversation the task and the bot were last in; 0 where none was
-- begun.
SELECT coalesce(max(conversation), 0)::int FROM cowork_errands WHERE node_id = @node_id AND bot_grn = @bot_grn;

-- name: TakeErrand :one
UPDATE cowork_errands
SET state = 'working', since = now(), runs = runs + 1, session_id = @session_id::uuid, run_key = @run_key::text,
    heard_at = now(), conversation = @conversation::int, fresh = @fresh, stopped_why = NULL
WHERE owner_grn = @owner_grn AND id = @id
RETURNING *;

-- name: HearErrand :one
-- A request in a run counts as a word of its key. It finds nothing
-- where the run is not the one at work.
UPDATE cowork_errands e SET heard_at = now()
FROM orgs o
WHERE e.owner_grn = @owner_grn AND e.id = @id AND e.bot_grn = @bot_grn AND e.state = 'working' AND e.runs = @run
  AND e.session_id = @session_id::uuid AND e.run_key = @run_key::text
  AND e.heard_at > now() - make_interval(secs => @unheard_seconds::int)
  AND o.grn = e.org_grn AND o.errands
RETURNING e.*;

-- name: LapseErrand :execrows
-- A run whose key was not heard in time, written as the clock has it.
UPDATE cowork_errands
SET state = 'stopped', since = heard_at + make_interval(secs => @unheard_seconds::int), stopped_why = 'unheard'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working'
  AND heard_at <= now() - make_interval(secs => @unheard_seconds::int);

-- name: StopErrand :execrows
UPDATE cowork_errands SET state = 'stopped', since = now(), stopped_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working' AND runs = @run AND session_id = @session_id::uuid
  AND heard_at > now() - make_interval(secs => @unheard_seconds::int);

-- name: ErrandsOfPC :many
-- What waits for a bot of the PC, and what the session has in hand.
SELECT e.* FROM cowork_errands e JOIN orgs o ON o.grn = e.org_grn AND o.errands
WHERE e.owner_grn = @owner_grn
  AND (e.state = 'waiting' AND EXISTS (
        SELECT 1 FROM personal_bots b WHERE b.grn = e.bot_grn AND b.owner_grn = e.owner_grn AND b.pc = @pc::text)
    OR e.state = 'working' AND e.session_id = @session_id::uuid)
ORDER BY e.since, e.id;

-- name: ErrandWaits :one
-- Whether an errand waits for a bot the PC of the runner says it has.
SELECT EXISTS (
    SELECT 1 FROM cowork_errands e
    JOIN orgs o ON o.grn = e.org_grn AND o.errands
    JOIN presence_states p ON p.participant_grn = e.bot_grn AND p.runner = @runner
    WHERE e.owner_grn = @owner_grn AND e.state = 'waiting'
      AND e.since > now() - make_interval(secs => @wait_seconds::int));

-- name: ErrandOwnerIn :one
SELECT EXISTS (SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @owner_grn);

-- name: StopWaitingErrand :exec
-- An errand that waited too long, written as the clock has it.
UPDATE cowork_errands SET state = 'stopped', since = @since, stopped_why = 'waited'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'waiting';

-- name: EndErrandOf :execrows
UPDATE cowork_errands SET state = 'over', since = now(), over_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state <> 'over';

-- name: LiveErrandsOfOwner :many
SELECT * FROM cowork_errands WHERE owner_grn = @owner_grn AND state <> 'over' ORDER BY made_at, id;
