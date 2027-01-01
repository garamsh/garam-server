-- name: StandingRun :one
-- A run that stands now, of the bot and at the place: one that did not
-- end, was not told to stop longer than the grace ago, and, at a
-- desktop, was renewed in time.
SELECT id, kind, outside, by_person, (stop_at IS NOT NULL)::boolean AS stopping FROM bot_runs
WHERE id = @id AND bot_grn = @bot_grn AND ended_at IS NULL
  AND (stop_at IS NULL OR stop_at > now() - @grace::interval)
  AND (instance_grn = sqlc.narg('instance_grn')::text
       OR session_id = sqlc.narg('session_id')::uuid AND renewed_at > now() - @renew_within::interval);

-- name: PlaceNames :one
SELECT EXISTS (
    SELECT 1 FROM bot_run_places
    WHERE instance_grn = sqlc.narg('instance_grn')::text OR session_id = sqlc.narg('session_id')::uuid
)::boolean;

-- name: RunStands :one
-- The bot is placed on the instance by a live declaration, now.
SELECT (r.ended_at IS NULL AND r.stop_at IS NULL)::boolean FROM bot_runs r
JOIN placed_bots p ON p.grn = r.bot_grn AND p.id = grn_id(r.bot_grn) AND p.instance_grn = r.instance_grn
WHERE r.id = @id AND r.bot_grn = @bot_grn AND r.instance_grn = @instance_grn::text;

-- name: NameSince :many
SELECT coalesce(instance_grn, bot_grn)::text AS grn, since FROM bot_run_places
WHERE instance_grn = ANY (@of::text[]) OR bot_grn = ANY (@of::text[]);

-- name: ForgetInstance :execrows
DELETE FROM bot_run_places WHERE instance_grn = @instance_grn::text;

-- name: ForgetBot :execrows
-- A session holds the runs of every bot of its user, so all of the
-- owner's are forgotten: none says which computer is put back.
DELETE FROM bot_run_places p
WHERE p.bot_grn = @bot_grn::text
   OR p.session_id IN (SELECT s.id FROM sessions s WHERE s.user_grn = @owner_grn);

-- name: RecordForgotten :exec
-- Who asked and by which operation are the transaction's setting.
INSERT INTO org_changes (org_grn, kind, item) VALUES (@org_grn, @kind, @item::text);

-- name: BotNames :one
SELECT EXISTS (SELECT 1 FROM bot_run_places WHERE bot_grn = @bot_grn::text)::boolean;

-- name: KeepBot :exec
INSERT INTO bot_run_places (bot_grn) VALUES (@bot_grn::text) ON CONFLICT DO NOTHING;

-- name: KeepPlace :exec
-- The first one stands. A place that went meanwhile is not kept.
INSERT INTO bot_run_places (instance_grn, session_id)
SELECT i.grn, NULL::uuid FROM instances i WHERE i.grn = sqlc.narg('instance_grn')::text
UNION ALL
SELECT NULL::text, s.id FROM sessions s WHERE s.id = sqlc.narg('session_id')::uuid
ON CONFLICT DO NOTHING;

-- name: BeginRun :one
INSERT INTO bot_runs (org_grn, bot_grn, kind, session_id, request_id, after_id, outside, by_person, task_id, renewed_at)
VALUES (@org_grn, @bot_grn, @kind, @session_id, @request_id, sqlc.narg('after_id'), @outside, @by_person, sqlc.narg('task_id'), now())
RETURNING id;

-- name: RunAskers :many
SELECT who_grn FROM bot_run_askers WHERE run_id = @run_id;

-- name: AskedInRun :many
-- Each who asked in the run as the policy service is asked about them: a
-- person who is active in the organization, a bot of it with its owner,
-- who is active too, a bot nobody owns, and the owner of a personal bot
-- that is none of the organization's. subject_grn is '' for one who is
-- none of these or a bot switched off. owns is that they own bot_grn.
SELECT DISTINCT a.who_grn,
    coalesce(CASE WHEN p.grn IS NOT NULL AND p.owner_grn IS NULL THEN p.grn ELSE o.grn END, '')::text AS subject_grn,
    coalesce(CASE WHEN p.owner_grn IS NOT NULL THEN p.grn END, '')::text AS actor_grn,
    EXISTS (SELECT 1 FROM registered_bots r
        WHERE r.org_grn = @org_grn AND r.grn = @bot_grn AND r.owner_grn = a.who_grn) AS owns
FROM bot_run_askers a
LEFT JOIN cowork_parties p ON p.org_grn = @org_grn AND p.grn = a.who_grn AND p.active
    AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = p.grn)
    AND NOT EXISTS (SELECT 1 FROM personal_bots x WHERE x.grn = p.grn AND x.switched_off_at IS NOT NULL)
LEFT JOIN personal_bots pb ON p.grn IS NULL AND pb.grn = a.who_grn AND pb.switched_off_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = pb.grn)
LEFT JOIN cowork_parties o ON o.org_grn = @org_grn AND o.grn = coalesce(p.owner_grn, pb.owner_grn)
    AND NOT o.bot AND o.active
WHERE a.run_id = @run_id;

-- name: AskersOfBotRun :many
-- Nobody for a run that is not the bot's.
SELECT a.who_grn FROM bot_run_askers a JOIN bot_runs r ON r.id = a.run_id
WHERE r.id = @run_id AND r.bot_grn = @bot_grn;

-- name: RunOfRequest :one
SELECT id, after_id, outside, by_person FROM bot_runs
WHERE session_id = @session_id::uuid AND bot_grn = @bot_grn AND request_id = @request_id::uuid;

-- name: AddAsker :exec
INSERT INTO bot_run_askers (run_id, who_grn) VALUES (@run_id, @who_grn) ON CONFLICT DO NOTHING;

-- name: LockTaskOfRun :exec
-- Holds off the writes of the task the run is on until the transaction
-- ends. It comes before the run's row, as it does in a write.
SELECT t.id FROM tasks t JOIN bot_runs r ON r.org_grn = t.org_grn AND r.task_id = t.id
WHERE r.id = @id
FOR SHARE OF t;

-- name: RunBefore :one
-- A run of the session, for another to go on in place of, and whether it
-- may: one that was cut off, or went quiet and is to be, was not told to
-- stop and that none took the place of. It is locked, so that a renewal
-- does not bring it back beside the other.
SELECT r.outside, r.by_person, r.task_id, ((r.ended IS NOT DISTINCT FROM 'cut_off' OR r.ended_at IS NULL AND r.renewed_at <= now() - @renew_within::interval)
    AND r.stop_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))::boolean AS may
FROM bot_runs r
WHERE r.id = @id AND r.bot_grn = @bot_grn AND r.session_id = @session_id::uuid AND r.kind = 'owner'
FOR UPDATE;

-- name: CutOffRun :exec
UPDATE bot_runs SET ended_at = now(), ended = 'cut_off' WHERE id = @id AND ended_at IS NULL;

-- name: LockRunsOf :exec
-- One request at a time begins a run of the bot from the session, so that
-- its open ones are counted right.
SELECT pg_advisory_xact_lock(hashtextextended('bot_runs ' || @session_id::text || ' ' || @bot_grn::text, 0));

-- name: OpenRuns :one
SELECT count(*) FROM bot_runs WHERE session_id = @session_id::uuid AND bot_grn = @bot_grn AND ended_at IS NULL;

-- name: RenewRun :execrows
UPDATE bot_runs SET renewed_at = now(), outside = outside OR @outside::boolean
WHERE id = @id AND bot_grn = @bot_grn AND session_id = @session_id::uuid AND ended_at IS NULL
  AND (stop_at IS NULL OR stop_at > now() - @grace::interval)
  AND renewed_at > now() - @renew_within::interval;

-- name: MarkRun :execrows
UPDATE bot_runs SET outside = true WHERE id = @id AND ended_at IS NULL;

-- name: RunHeld :one
SELECT EXISTS (
    SELECT 1 FROM bot_runs WHERE id = @id AND bot_grn = @bot_grn AND session_id = @session_id::uuid
)::boolean;

-- name: EndRun :one
-- Ends the run where it is still open, and answers it either way.
WITH held AS (
    SELECT o.id FROM bot_runs o
    WHERE o.id = @id AND o.bot_grn = @bot_grn AND o.session_id = @session_id::uuid
    FOR UPDATE
), over AS (
    UPDATE bot_runs r SET ended_at = now(), ended = @ended::text
    FROM held WHERE r.id = held.id AND r.ended_at IS NULL
)
SELECT held.id FROM held;

-- name: EndQuietRuns :exec
-- A row another transaction holds is left to the next pass.
UPDATE bot_runs SET ended_at = now(), ended = CASE WHEN stop_at IS NULL THEN 'cut_off' ELSE 'stopped' END
WHERE id IN (
    SELECT q.id FROM bot_runs q
    WHERE q.ended_at IS NULL AND (
        q.stop_at <= now() - @grace::interval
        OR q.instance_grn IS NULL AND (q.session_id IS NULL OR q.renewed_at <= now() - @renew_within::interval))
    ORDER BY q.begun_at
    LIMIT @max
    FOR UPDATE SKIP LOCKED
);

-- name: ForgetRuns :exec
DELETE FROM bot_runs WHERE id IN (
    SELECT o.id FROM bot_runs o WHERE o.ended_at <= now() - @kept::interval
    ORDER BY o.ended_at
    LIMIT @max
    FOR UPDATE SKIP LOCKED
);

-- name: EndTurnRuns :exec
-- Ends what a turn was handed out with before.
UPDATE bot_runs SET ended_at = now(), ended = @ended::text WHERE turn_id = @turn_id::uuid AND ended_at IS NULL;

-- name: DropTurnRun :exec
DELETE FROM bot_runs WHERE turn_id = @turn_id::uuid AND ended_at IS NULL;

-- name: BeginTurnRun :one
-- No row for a bot that is placed on no instance any more.
INSERT INTO bot_runs (org_grn, bot_grn, kind, instance_grn, turn_id)
SELECT p.org_grn, p.grn, @kind, p.instance_grn, @turn_id::uuid
FROM placed_bots p WHERE p.org_grn = @org_grn AND p.grn = @bot_grn AND p.id = grn_id(@bot_grn)
RETURNING id;

-- name: StopTurnsByThemselves :exec
-- Writes the stop on the turn of each run StopRunsByThemselves would
-- tell, which is where the process hears of it. It goes first, so that
-- a turn is locked before its run, as every other stop locks them.
UPDATE bot_chat_turns SET stopped_at = now()
WHERE id IN (SELECT r.turn_id FROM bot_runs r
    WHERE r.org_grn = @org_grn AND (sqlc.narg('bot_grn')::text IS NULL OR r.bot_grn = sqlc.narg('bot_grn')::text)
      AND r.kind NOT IN ('chat', 'owner') AND r.ended_at IS NULL AND r.stop_at IS NULL)
  AND stopped_at IS NULL AND completed_at IS NULL;

-- name: StopRunsByThemselves :exec
-- Tells the runs of clusters' bots that nobody's turn began to stop: of
-- one bot, or with none of every bot of the organization.
UPDATE bot_runs SET stop_at = now()
WHERE org_grn = @org_grn AND (sqlc.narg('bot_grn')::text IS NULL OR bot_grn = sqlc.narg('bot_grn')::text)
  AND kind NOT IN ('chat', 'owner') AND ended_at IS NULL AND stop_at IS NULL;

-- name: CountRunsByThemselves :one
SELECT count(*) FROM bot_runs
WHERE org_grn = @org_grn AND (sqlc.narg('bot_grn')::text IS NULL OR bot_grn = sqlc.narg('bot_grn')::text)
  AND kind NOT IN ('chat', 'owner') AND ended_at IS NULL AND stop_at IS NULL;

-- name: ShownRuns :many
-- The runs of one bot a viewer is listed, the latest first. One that did
-- not begin has no state to show. An ended one is answered to who asked
-- and, of a run nobody's turn began, to who may configure the bot.
SELECT r.id, r.kind, r.outside, r.begun_at, r.ended_at, r.ended, r.task_id,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id ORDER BY a.who_grn)::text[] AS askers,
    EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn) AS asked
FROM bot_runs r
WHERE r.org_grn = @org_grn AND r.bot_grn = @bot_grn
    AND (r.ended_at IS NULL OR r.ended_at > now() - @kept::interval AND r.ended NOT IN ('not_begun', 'not_chosen'))
    AND (r.ended_at IS NULL
        OR @configures::boolean AND r.kind IN ('given', 'automation', 'wait')
        OR EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn))
    AND (sqlc.narg('state')::text IS NULL OR coalesce(r.ended, 'running') = sqlc.narg('state')::text)
    AND (sqlc.narg('before_at')::timestamptz IS NULL
        OR (r.begun_at, r.id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY r.begun_at DESC, r.id DESC
LIMIT @most;

-- name: ShownRun :one
-- One run as ShownRuns would list it, found by its ID.
SELECT r.id, r.kind, r.outside, r.begun_at, r.ended_at, r.ended, r.task_id,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id ORDER BY a.who_grn)::text[] AS askers,
    EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn) AS asked
FROM bot_runs r
WHERE r.id = @id AND r.org_grn = @org_grn AND r.bot_grn = @bot_grn
    AND (r.ended_at IS NULL OR r.ended_at > now() - @kept::interval AND r.ended NOT IN ('not_begun', 'not_chosen'))
    AND (r.ended_at IS NULL
        OR @configures::boolean AND r.kind IN ('given', 'automation', 'wait')
        OR EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn));

-- name: RunToStop :one
-- A run ShownRuns leaves out for how or when it ended is none.
SELECT r.kind, (r.ended_at IS NOT NULL)::boolean AS over,
    EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn) AS asked
FROM bot_runs r
WHERE r.id = @id AND r.org_grn = @org_grn AND r.bot_grn = @bot_grn
    AND (r.ended_at IS NULL OR r.ended_at > now() - @kept::interval AND r.ended NOT IN ('not_begun', 'not_chosen'));

-- name: StopTurnOfRun :exec
-- Writes the stop on the turn of the run, which is where the process
-- hears of it. It goes first, so that a turn is locked before its run.
UPDATE bot_chat_turns SET stopped_at = now()
WHERE id = (SELECT r.turn_id FROM bot_runs r WHERE r.id = @id AND r.ended_at IS NULL)
    AND stopped_at IS NULL AND completed_at IS NULL;

-- name: TellRunToStop :exec
UPDATE bot_runs SET stop_at = now() WHERE id = @id AND ended_at IS NULL AND stop_at IS NULL;

-- name: CopyAskers :exec
-- Who asked in one run asked in the one that goes on in its place.
INSERT INTO bot_run_askers (run_id, who_grn)
SELECT @to_run::uuid, a.who_grn FROM bot_run_askers a WHERE a.run_id = @from_run::uuid
ON CONFLICT DO NOTHING;

-- name: RunsOnTask :many
-- The runs in hand on a task. One told to stop still stands for a while,
-- so it is among them, and so is one cut off that another may yet go on
-- in place of.
SELECT id, bot_grn FROM bot_runs r
WHERE r.org_grn = @org_grn AND r.task_id = @task_id::uuid
    AND (r.ended_at IS NULL OR r.ended = 'cut_off' AND r.stop_at IS NULL
        AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))
ORDER BY r.id;

-- name: StopRun :exec
-- Tells the run to stop as of since, unless it was told before then. One
-- cut off is told too, so that nothing goes on in its place.
UPDATE bot_runs SET stop_at = least(coalesce(stop_at, now() - @since::interval), now() - @since::interval)
WHERE id = @id AND (ended_at IS NULL OR ended = 'cut_off');

-- name: RunsOf :many
-- The runs of a bot before a position, the latest first, with who asked
-- in each.
SELECT r.id, r.kind, r.outside, r.begun_at, r.ended_at, r.ended,
       ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id ORDER BY a.who_grn)::text[] AS askers
FROM bot_runs r
WHERE r.org_grn = @org_grn AND r.bot_grn = @bot_grn AND (sqlc.narg('before_at')::timestamptz IS NULL
    OR (r.begun_at, r.id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY r.begun_at DESC, r.id DESC LIMIT @most;
