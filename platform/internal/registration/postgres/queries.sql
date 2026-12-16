-- name: HoldMembership :one
SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @user_grn FOR UPDATE;

-- name: CountRegistrations :one
SELECT (count(*) FILTER (WHERE state <> 'ended'))::int AS open, count(*)::int AS total
FROM registered_bots
WHERE org_grn = @org_grn AND owner_grn = @owner_grn;

-- name: InsertRegisteredBot :exec
INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, started_by, runs_on, isolation, soul, soul_version)
VALUES (@grn, @org_grn, @owner_grn, @name, @state, @started_by,
        sqlc.narg('runs_on'), sqlc.narg('isolation'), sqlc.narg('soul'), sqlc.narg('soul_version'));

-- name: GetRegisteredBot :one
SELECT sqlc.embed(b), u.nickname AS owner_name
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.grn = @grn;

-- name: ListActiveRegisteredBots :many
SELECT sqlc.embed(b), u.nickname AS owner_name
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.org_grn = @org_grn AND b.state = 'active'
ORDER BY b.created_at, b.grn
LIMIT @max;

-- name: ListRegisteredBots :many
SELECT sqlc.embed(b), u.nickname AS owner_name
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.org_grn = @org_grn
  AND (sqlc.narg('owner_grn')::text IS NULL OR b.owner_grn = sqlc.narg('owner_grn')::text)
ORDER BY b.created_at DESC, b.grn
LIMIT @max;

-- name: ReviseRegisteredBotSoul :one
UPDATE registered_bots SET soul = @soul, soul_version = soul_version + 1
WHERE grn = @grn AND owner_grn = @owner_grn AND state = 'requested'
RETURNING grn;

-- name: ApproveRegisteredBot :one
UPDATE registered_bots SET state = 'active', decided_at = now()
WHERE grn = @grn AND state = 'requested' AND soul_version = @soul_version
RETURNING grn;

-- name: AnswerRegisteredBotInvitation :one
UPDATE registered_bots
SET state = 'requested', name = @name, runs_on = @runs_on, isolation = @isolation,
    soul = @soul, soul_version = 1
WHERE grn = @grn AND owner_grn = @owner_grn AND state = 'invited'
RETURNING grn;

-- name: SetRegisteredBotIsolation :one
UPDATE registered_bots
SET isolation = @isolation,
    place_changed_at = CASE WHEN state = 'active' AND isolation IS DISTINCT FROM @isolation
        THEN now() ELSE place_changed_at END,
    soul_version = CASE WHEN state = 'requested' AND isolation IS DISTINCT FROM @isolation
        THEN soul_version + 1 ELSE soul_version END
WHERE grn = @grn AND owner_grn = @owner_grn AND state IN ('requested', 'active')
RETURNING grn;

-- name: SetRegisteredBotRunsOn :one
UPDATE registered_bots
SET runs_on = @runs_on,
    place_changed_at = CASE WHEN state = 'active' AND runs_on IS DISTINCT FROM @runs_on
        THEN now() ELSE place_changed_at END,
    soul_version = CASE WHEN state = 'requested' AND runs_on IS DISTINCT FROM @runs_on
        THEN soul_version + 1 ELSE soul_version END
WHERE grn = @grn AND owner_grn = @owner_grn AND state IN ('requested', 'active')
RETURNING grn;

-- name: EndRegisteredBot :exec
UPDATE registered_bots SET state = 'ended', ended_at = now()
WHERE grn = @grn AND state <> 'ended';

-- name: SendRegisteredBotMail :one
INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
SELECT b.grn, @person_grn::text, 'in', @body::text
FROM registered_bots b
WHERE b.grn = @bot_grn AND b.state = 'active'
  AND (SELECT count(*) FROM registered_bot_mail w
       WHERE w.bot_grn = b.grn AND w.direction = 'in' AND w.taken_at IS NULL) < @max_waiting::bigint
RETURNING id, bot_grn, person_grn, direction, body, in_reply_to, created_at;

-- name: ListWaitingMailOfBot :many
SELECT m.id, m.bot_grn, m.person_grn, m.direction, m.body, m.in_reply_to, m.created_at
FROM registered_bot_mail m JOIN registered_bots b ON b.grn = m.bot_grn
JOIN org_members s ON s.org_grn = b.org_grn AND s.user_grn = m.person_grn
WHERE m.bot_grn = @bot_grn AND b.state = 'active'
  AND m.direction = 'in' AND m.taken_at IS NULL
ORDER BY m.created_at, m.id
LIMIT @max;

-- name: TakeRegisteredBotMail :one
UPDATE registered_bot_mail m SET taken_at = COALESCE(m.taken_at, now())
FROM registered_bots b
WHERE m.id = @id AND m.direction = 'in' AND b.grn = m.bot_grn
  AND m.bot_grn = @bot_grn AND b.state = 'active'
RETURNING m.id;

-- name: ReplyRegisteredBotMail :one
INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body, in_reply_to)
SELECT m.bot_grn, m.person_grn, 'out', @body, m.id
FROM registered_bot_mail m JOIN registered_bots b ON b.grn = m.bot_grn
JOIN org_members s ON s.org_grn = b.org_grn AND s.user_grn = m.person_grn
WHERE m.id = @id AND m.direction = 'in' AND m.bot_grn = @bot_grn AND b.state = 'active'
RETURNING id, bot_grn, person_grn, direction, body, in_reply_to, created_at;

-- name: ListRegisteredBotReplies :many
SELECT id, bot_grn, person_grn, direction, body, in_reply_to, created_at
FROM registered_bot_mail m
WHERE m.person_grn = @person_grn AND m.direction = 'out'
  AND (m.created_at < @before OR (m.created_at = @before AND m.id > @after_id::text))
  AND EXISTS (SELECT 1 FROM registered_bots b JOIN org_members om
              ON om.org_grn = b.org_grn AND om.user_grn = m.person_grn
              WHERE b.grn = m.bot_grn AND b.state = 'active')
ORDER BY m.created_at DESC, m.id
LIMIT @max;

-- name: LockActiveBotOfOwner :one
SELECT grn FROM registered_bots
WHERE grn = @grn AND owner_grn = @owner_grn AND state = 'active'
FOR UPDATE;

-- name: HasRegisteredBotCredential :one
SELECT EXISTS (SELECT 1 FROM registered_bot_credentials WHERE bot_grn = @bot_grn);

-- name: PutRegisteredBotCredential :exec
INSERT INTO registered_bot_credentials (bot_grn, token_hash) VALUES (@bot_grn, @token_hash)
ON CONFLICT (bot_grn) DO UPDATE SET token_hash = EXCLUDED.token_hash, created_at = now();

-- name: RecordRegisteredBotRotation :one
INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at)
SELECT @bot_grn::text, 'owner', 'credential', now()
WHERE (SELECT count(*) FROM registered_bot_access_traces t
       WHERE t.bot_grn = @bot_grn AND t.target = 'credential') < @max_rotations::bigint
RETURNING id;

-- name: DeleteRegisteredBotCredential :exec
DELETE FROM registered_bot_credentials WHERE bot_grn = @bot_grn;

-- name: AuthenticateRegisteredBot :one
SELECT c.bot_grn FROM registered_bot_credentials c JOIN registered_bots b ON b.grn = c.bot_grn
WHERE c.token_hash = @token_hash AND b.state = 'active';

-- name: RecordRegisteredBotAccess :one
INSERT INTO registered_bot_access_traces (bot_grn, actor, target, opened_at)
SELECT b.grn, @actor::text, @target::text, @opened_at::timestamptz
FROM registered_bots b
WHERE b.grn = @bot_grn AND b.state = 'active'
  AND (SELECT count(*) FROM registered_bot_access_traces t
       WHERE t.bot_grn = b.grn AND t.target <> 'credential') < @max_traces::bigint
  AND (SELECT count(*) FROM registered_bot_access_traces t
       WHERE t.bot_grn = b.grn AND t.target <> 'credential'
         AND t.recorded_at > now() - interval '1 minute') < @max_per_minute::bigint
RETURNING id, bot_grn, actor, target, opened_at, recorded_at;

-- name: CountRegisteredBotAccesses :one
SELECT count(*)::bigint FROM registered_bot_access_traces
WHERE bot_grn = @bot_grn AND target <> 'credential';

-- name: MarkRegisteredBotTraceFull :exec
UPDATE registered_bots SET trace_full_at = COALESCE(trace_full_at, now()) WHERE grn = @grn;

-- name: ListRegisteredBotAccesses :many
SELECT id, bot_grn, actor, target, opened_at, recorded_at
FROM registered_bot_access_traces
WHERE bot_grn = @bot_grn
  AND (opened_at < @before OR (opened_at = @before AND id > @after_id::text))
ORDER BY opened_at DESC, id
LIMIT @max;

-- name: ListOrgRegisteredBotAccesses :many
SELECT t.id, t.bot_grn, b.name AS bot_name, t.actor, t.target, t.opened_at, t.recorded_at
FROM registered_bot_access_traces t
JOIN registered_bots b ON b.grn = t.bot_grn
WHERE b.org_grn = @org_grn
  AND (t.opened_at < @before OR (t.opened_at = @before AND t.id < @before_id::text))
ORDER BY t.opened_at DESC, t.id DESC
LIMIT @max;
