-- name: HoldMembership :one
SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @user_grn FOR UPDATE;

-- name: CountHeld :one
SELECT h.open::integer AS open, h.total::integer AS total FROM bot_seats_held(@org_grn, @owner_grn) h;

-- name: IdentifierTaken :one
-- Whether a bot has or had the identifier (migration 000190).
SELECT EXISTS (SELECT 1 FROM bot_identifiers WHERE grn = @grn)::boolean AS taken;

-- name: InsertRegisteredBot :exec
INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_sealed, key_version, soul_version)
VALUES (@grn, @org_grn, @owner_grn, @name, 'requested', @isolation, @soul, sqlc.narg('soul_sealed'), @key_version, 1);

-- name: PutSeatedBot :one
-- The bot an acceptance puts in a seat: a new registration, or the one an
-- application of before is, which keeps its GRN.
INSERT INTO registered_bots (grn, org_grn, owner_grn, name, state, isolation, soul, soul_sealed, key_version, soul_version, job, seat_grn, decided_at,
                             engine, company, model, ai_told_at)
VALUES (@grn, @org_grn, @owner_grn, @name, 'active', @isolation, @soul, sqlc.narg('soul_sealed'), @key_version, @soul_version, @job, @seat_grn, now(),
        sqlc.narg('engine')::text, sqlc.narg('company'), sqlc.narg('model'), CASE WHEN sqlc.narg('engine')::text IS NOT NULL THEN now() END)
ON CONFLICT (grn) DO UPDATE SET
    name = EXCLUDED.name, state = 'active', isolation = EXCLUDED.isolation, soul = EXCLUDED.soul,
    soul_sealed = EXCLUDED.soul_sealed, key_version = EXCLUDED.key_version,
    soul_version = EXCLUDED.soul_version, job = EXCLUDED.job, seat_grn = EXCLUDED.seat_grn, decided_at = now(),
    engine = EXCLUDED.engine, company = EXCLUDED.company, model = EXCLUDED.model, ai_told_at = EXCLUDED.ai_told_at
WHERE registered_bots.state = 'requested' AND registered_bots.owner_grn = EXCLUDED.owner_grn
RETURNING grn;

-- name: RetellSeatedBot :exec
-- The terms a bot in a seat runs with from now on.
UPDATE registered_bots SET name = @name, soul = @soul, soul_sealed = sqlc.narg('soul_sealed'), key_version = @key_version,
    soul_version = @soul_version, job = @job
WHERE grn = @grn AND state = 'active';

-- name: MemoryOwner :one
SELECT owner_grn FROM bot_memory_owners WHERE bot_grn = @bot_grn;

-- name: Memories :many
SELECT m.bot_grn, coalesce(b.name, '')::text AS name, m.org_grn, o.name AS org_name
FROM bot_memory_owners m JOIN orgs o ON o.grn = m.org_grn LEFT JOIN registered_bots b ON b.grn = m.bot_grn
WHERE m.owner_grn = @owner_grn ORDER BY m.bot_grn;

-- name: GetRegisteredBot :one
SELECT sqlc.embed(b), u.nickname AS owner_name
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.grn = @grn;

-- name: GetRegisteredBotSoul :one
SELECT org_grn, soul, soul_sealed, key_version, soul_version FROM registered_bots WHERE grn = @grn;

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
ORDER BY b.created_at DESC, b.grn
LIMIT @max;

-- name: ReviseRegisteredBotSoul :one
UPDATE registered_bots SET soul = @soul, soul_sealed = sqlc.narg('soul_sealed'), key_version = @key_version, soul_version = soul_version + 1
WHERE grn = @grn AND state = 'requested' AND bot_seat_in_step(grn)
RETURNING grn;

-- name: ApproveRegisteredBot :one
UPDATE registered_bots SET state = 'active', decided_at = now()
WHERE grn = @grn AND state = 'requested' AND soul_version = @soul_version AND bot_seat_in_step(grn)
RETURNING grn;

-- name: SetRegisteredBotIsolation :one
UPDATE registered_bots
SET isolation = @isolation,
    place_changed_at = CASE WHEN state = 'active' AND isolation IS DISTINCT FROM @isolation
        THEN now() ELSE place_changed_at END,
    soul_version = CASE WHEN state = 'requested' AND isolation IS DISTINCT FROM @isolation AND bot_seat_in_step(grn)
        THEN soul_version + 1 ELSE soul_version END
WHERE grn = @grn AND state IN ('requested', 'active')
RETURNING grn;

-- name: SetRegisteredBotAI :one
UPDATE registered_bots
SET engine = @engine, company = sqlc.narg('company'), model = sqlc.narg('model'), ai_told_at = now()
WHERE grn = @grn AND state IN ('requested', 'active')
RETURNING grn;

-- name: SetRegisteredBotLook :one
UPDATE registered_bots SET look = sqlc.narg('look')
WHERE grn = @grn AND state IN ('requested', 'active')
RETURNING grn;

-- name: EndRegisteredBot :exec
UPDATE registered_bots SET state = 'ended', ended_at = now()
WHERE grn = @grn AND state <> 'ended';

-- name: BotMailOrg :one
-- The organization of a bot that may hold and write mail now, empty for
-- any other.
SELECT COALESCE(bot_mail_org(@bot::text), '')::text AS org_grn;

-- name: SendRegisteredBotMail :one
-- Mail from a member, or from another bot of the same organization,
-- which answers the mail in_reply_to names where it names one.
INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, body_sealed, key_version, in_reply_to)
SELECT @id::text, @bot_grn::text, sqlc.narg('person_grn')::text, sqlc.narg('from_bot_grn')::text, 'in',
    @body::text, @body_sealed::bytea, @key_version::integer, sqlc.narg('in_reply_to')::text
WHERE bot_mail_org(@bot_grn) IS NOT NULL
  AND (sqlc.narg('from_bot_grn')::text IS NULL OR bot_mail_org(sqlc.narg('from_bot_grn')) = bot_mail_org(@bot_grn))
  AND (SELECT count(*) FROM registered_bot_mail w
       WHERE w.bot_grn = @bot_grn AND w.direction = 'in' AND w.taken_at IS NULL) < @max_waiting::bigint
RETURNING created_at, coalesce(outside, true)::boolean AS outside;

-- name: ListWaitingMailOfBot :many
SELECT m.*
FROM registered_bot_mail m
WHERE m.bot_grn = @bot_grn AND m.direction = 'in' AND m.taken_at IS NULL
  AND (EXISTS (SELECT 1 FROM org_members s WHERE s.org_grn = bot_mail_org(m.bot_grn) AND s.user_grn = m.person_grn)
    OR bot_mail_org(m.from_bot_grn) = bot_mail_org(m.bot_grn))
  AND (sqlc.narg('after')::timestamptz IS NULL OR (m.created_at, m.id) > (sqlc.narg('after')::timestamptz, @after_id::text))
ORDER BY m.created_at, m.id
LIMIT @max;

-- name: TakeRegisteredBotMail :one
UPDATE registered_bot_mail m SET taken_at = COALESCE(m.taken_at, now())
WHERE m.id = @id AND m.direction = 'in' AND m.bot_grn = @bot_grn AND bot_mail_org(m.bot_grn) IS NOT NULL
RETURNING m.id;

-- name: GetMailOfBot :one
-- One piece of mail the bot holds, taken or not, whose writer is still
-- of its organization.
SELECT m.*
FROM registered_bot_mail m
WHERE m.id = @id AND m.bot_grn = @bot_grn AND m.direction = 'in'
  AND (EXISTS (SELECT 1 FROM org_members s WHERE s.org_grn = bot_mail_org(m.bot_grn) AND s.user_grn = m.person_grn)
    OR bot_mail_org(m.from_bot_grn) = bot_mail_org(m.bot_grn));

-- name: ReplyRegisteredBotMail :one
-- The bot's answer to a member. An answer to a bot is mail for it,
-- which SendRegisteredBotMail stores.
INSERT INTO registered_bot_mail (id, bot_grn, person_grn, direction, body, body_sealed, key_version, in_reply_to)
SELECT @id::text, m.bot_grn, m.person_grn, 'out', @body::text, @body_sealed::bytea, @key_version::integer, m.id
FROM registered_bot_mail m
JOIN org_members s ON s.org_grn = bot_mail_org(m.bot_grn) AND s.user_grn = m.person_grn
WHERE m.id = @in_reply_to AND m.direction = 'in' AND m.bot_grn = @bot_grn
RETURNING created_at, coalesce(outside, true)::boolean AS outside;

-- name: ListRegisteredBotReplies :many
SELECT m.*
FROM registered_bot_mail m
WHERE m.person_grn = @person_grn::text AND m.direction = 'out'
  AND (m.created_at < @before OR (m.created_at = @before AND m.id > @after_id::text))
  AND EXISTS (SELECT 1 FROM org_members om
              WHERE om.org_grn = bot_mail_org(m.bot_grn) AND om.user_grn = m.person_grn
                AND om.suspended_at IS NULL)
ORDER BY m.created_at DESC, m.id
LIMIT @max;

-- name: LockActiveRegisteredBot :one
SELECT grn FROM registered_bots
WHERE grn = @grn AND state = 'active'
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

-- A bot does nothing while its registrant's account is being deleted
-- (garam ADR-0420), under a credential stored as that was asked for too.
-- name: AuthenticateRegisteredBot :one
SELECT c.bot_grn FROM registered_bot_credentials c
JOIN registered_bots b ON b.grn = c.bot_grn JOIN users u ON u.grn = b.owner_grn
WHERE c.token_hash = @token_hash AND b.state = 'active' AND u.deletion_requested_at IS NULL;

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

-- name: BotInSeat :one
SELECT grn FROM registered_bots WHERE seat_grn = @seat_grn::text AND state = 'active';

-- What an organization's own file has of these tables, a page at a time:
-- each row as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).
-- name: ExportRegistered :many
SELECT b.grn AS key, json_strip_nulls(json_build_object('id', b.grn, 'name', b.name, 'owner', b.owner_grn, 'seat', b.seat_grn,
    'state', b.state, 'isolation', b.isolation, 'job', b.job, 'soulVersion', b.soul_version, 'look', b.look,
    'engine', b.engine, 'company', b.company, 'model', b.model, 'aiToldAt', b.ai_told_at, 'createdAt', b.created_at,
    'decidedAt', b.decided_at, 'placeChangedAt', b.place_changed_at, 'endedAt', b.ended_at)) AS value,
    b.soul, b.soul_sealed, b.key_version
FROM registered_bots b
WHERE b.org_grn = @org_grn AND b.grn > @after::text AND (@only::text = '' OR b.grn = @only)
ORDER BY b.grn LIMIT @most;

-- name: MailByID :one
SELECT * FROM registered_bot_mail WHERE id = @id;

-- name: ListMailBetween :many
-- What a person and a bot wrote each other, the latest first. bots are
-- the names its mail is kept under: its own and its seat's.
SELECT * FROM registered_bot_mail
WHERE bot_grn = ANY(@bots::text[]) AND person_grn = @person_grn::text
  AND (sqlc.narg('before')::timestamptz IS NULL OR (created_at, id) < (sqlc.narg('before')::timestamptz, @before_id::text))
ORDER BY created_at DESC, id DESC
LIMIT @max;

-- name: LatestMail :many
-- When a person and each bot of an organization last wrote to one
-- another. prefix is what the organization's GRNs begin with.
SELECT bot_grn, max(created_at)::timestamptz AS at FROM registered_bot_mail
WHERE person_grn = @person_grn::text AND starts_with(bot_grn, @prefix::text)
GROUP BY bot_grn;
