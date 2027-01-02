-- name: StandingRun :one
-- A run that stands now, of the bot and at the place: one that did not
-- end, was not told to stop longer than the grace ago, and, at a
-- desktop, was renewed in time.
SELECT id, kind, outside, by_person, task_id, (stop_at IS NOT NULL)::boolean AS stopping FROM bot_runs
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
SELECT id, kind, after_id, split_from, outside, by_person, task_id, conversation FROM bot_runs
WHERE session_id = @session_id::uuid AND bot_grn = @bot_grn AND request_id = @request_id::uuid;

-- name: AddAsker :exec
INSERT INTO bot_run_askers (run_id, who_grn) VALUES (@run_id, @who_grn) ON CONFLICT DO NOTHING;

-- name: AddAskerMidway :exec
-- One who wrote to the task of a run in hand. Who asked from the start
-- stays so.
INSERT INTO bot_run_askers (run_id, who_grn, added_midway) VALUES (@run_id, @who_grn, true) ON CONFLICT DO NOTHING;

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
SELECT r.kind, r.outside, r.by_person, r.task_id, ((r.ended IS NOT DISTINCT FROM 'cut_off' OR r.ended_at IS NULL AND r.renewed_at <= now() - @renew_within::interval)
    AND r.stop_at IS NULL AND r.restarted_at IS NULL AND r.split_from IS NULL
    AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))::boolean AS may,
    coalesce(r.conversation, '')::text AS conversation, r.depth
FROM bot_runs r
WHERE r.id = @id AND r.bot_grn = @bot_grn AND r.session_id = @session_id::uuid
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

-- name: EndRun :exec
UPDATE bot_runs SET ended_at = now(), ended = @ended::text WHERE id = @id AND ended_at IS NULL;

-- name: EndQuietRuns :exec
-- A row another transaction holds is left to the next pass. Of given work at
-- a desktop that was told to stop and said nothing, garam does not know
-- whether it began, so it is set aside for who asked to restart.
UPDATE bot_runs SET ended_at = now(), ended = CASE
        WHEN stop_at IS NULL THEN 'cut_off'
        WHEN kind = 'given' AND turn_id IS NULL THEN 'set_aside'
        ELSE 'stopped'
    END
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
INSERT INTO bot_runs (org_grn, bot_grn, kind, instance_grn, turn_id, outside)
SELECT p.org_grn, p.grn, @kind, p.instance_grn, @turn_id::uuid, @outside::boolean
FROM placed_bots p WHERE p.org_grn = @org_grn AND p.grn = @bot_grn AND p.id = grn_id(@bot_grn)
RETURNING id;

-- The run a write is made in, held so that its mark does not change
-- before that write is committed.
-- name: HeldRun :one
SELECT kind, outside, by_person FROM bot_runs
WHERE id = @id AND bot_grn = @bot_grn AND ended_at IS NULL
FOR SHARE;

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
  AND kind NOT IN ('chat', 'owner') AND session_id IS NULL AND ended_at IS NULL AND stop_at IS NULL;

-- name: CountRunsByThemselves :one
SELECT count(*) FROM bot_runs
WHERE org_grn = @org_grn AND (sqlc.narg('bot_grn')::text IS NULL OR bot_grn = sqlc.narg('bot_grn')::text)
  AND kind NOT IN ('chat', 'owner') AND session_id IS NULL AND ended_at IS NULL AND stop_at IS NULL;

-- name: ShownRuns :many
-- The runs of one bot a viewer is listed, the latest first. One that did
-- not begin has no state to show. An ended one is answered to who asked
-- and, of a run nobody's turn began, to who may configure the bot.
SELECT r.id, r.kind, r.outside, r.begun_at, r.ended_at, r.ended, r.task_id,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id ORDER BY a.who_grn)::text[] AS askers,
    EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn) AS asked,
    (r.ended IS NOT NULL AND r.ended IN ('cut_off', 'set_aside') AND r.restarted_at IS NULL
        AND EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id WHERE w.run_id = r.id
            AND (i.of_type <> 'slack_call' OR EXISTS (SELECT 1 FROM slack_words s WHERE s.call_id = i.of_id)))
        AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))::boolean AS restartable
FROM bot_runs r
WHERE r.org_grn = @org_grn AND r.bot_grn = @bot_grn
    AND (r.ended_at IS NULL OR r.ended_at > now() - @kept::interval AND r.ended NOT IN ('not_begun', 'not_chosen'))
    AND (r.ended_at IS NULL
        OR @configures::boolean AND r.kind IN ('given', 'automation', 'wait', 'slack')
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
    EXISTS (SELECT 1 FROM bot_run_askers a WHERE a.run_id = r.id AND a.who_grn = @who_grn) AS asked,
    (r.ended IS NOT NULL AND r.ended IN ('cut_off', 'set_aside') AND r.restarted_at IS NULL
        AND EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id WHERE w.run_id = r.id
            AND (i.of_type <> 'slack_call' OR EXISTS (SELECT 1 FROM slack_words s WHERE s.call_id = i.of_id)))
        AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))::boolean AS restartable
FROM bot_runs r
WHERE r.id = @id AND r.org_grn = @org_grn AND r.bot_grn = @bot_grn
    AND (r.ended_at IS NULL OR r.ended_at > now() - @kept::interval AND r.ended NOT IN ('not_begun', 'not_chosen'))
    AND (r.ended_at IS NULL
        OR @configures::boolean AND r.kind IN ('given', 'automation', 'wait', 'slack')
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
-- And the runs split from it. One that ended and could be split from is
-- told too, so that no more is split from it.
UPDATE bot_runs SET stop_at = now()
WHERE (id = @id::uuid OR split_from = @id::uuid) AND stop_at IS NULL
    AND (ended_at IS NULL OR id = @id::uuid AND kind = 'given' AND session_id IS NOT NULL
        AND split_from IS NULL AND ended IN ('done', 'failed', 'stopped'));

-- name: HoldRun :one
-- A run that is about to be stopped, before what is split from it, as
-- every transaction that holds both takes them.
SELECT id FROM bot_runs WHERE id = @id FOR NO KEY UPDATE;

-- name: HoldSplitRuns :many
-- Read after HoldRun, so that one split while that waited is among them.
SELECT id FROM bot_runs WHERE split_from = @id::uuid ORDER BY id FOR NO KEY UPDATE;

-- name: CopyAskers :exec
-- Who asked in one run asked in the one that goes on in its place.
INSERT INTO bot_run_askers (run_id, who_grn, added_midway)
SELECT @to_run::uuid, a.who_grn, a.added_midway FROM bot_run_askers a WHERE a.run_id = @from_run::uuid
ON CONFLICT DO NOTHING;

-- name: RunsOnTask :many
-- The runs in hand on a task. One told to stop still stands for a while,
-- so it is among them, and so is one cut off that another may yet go on
-- in place of, one that ended and may still be split from, and one that
-- made a wait which did not begin. Those split from another come after
-- it.
SELECT id, bot_grn FROM bot_runs r
WHERE r.org_grn = @org_grn AND r.task_id = @task_id::uuid
    AND (r.ended_at IS NULL OR r.ended = 'cut_off' AND r.stop_at IS NULL
        AND NOT EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id)
        OR r.kind = 'given' AND r.split_from IS NULL AND r.stop_at IS NULL AND r.session_id IS NOT NULL
        AND r.ended IN ('done', 'failed', 'stopped') AND r.begun_at > now() - @given_for::interval
        OR EXISTS (SELECT 1 FROM bot_waits w LEFT JOIN bot_chat_turns c ON c.id = w.turn_id
            WHERE w.run_id = r.id AND (c.id IS NULL OR c.begun_at IS NULL AND c.completed_at IS NULL)))
ORDER BY r.split_from IS NOT NULL, r.id;

-- name: StopRun :exec
-- Tells the run, and those split from it, to stop as of since, unless it
-- was told before then. One cut off is told too, so that nothing goes on
-- in its place.
UPDATE bot_runs SET stop_at = least(coalesce(stop_at, now() - @since::interval), now() - @since::interval)
WHERE (id = @id::uuid OR split_from = @id::uuid)
    AND (ended_at IS NULL OR ended = 'cut_off' OR id = @id::uuid AND kind = 'given' AND session_id IS NOT NULL
        AND split_from IS NULL AND ended IN ('done', 'failed', 'stopped'));

-- name: RunForRestart :one
-- The run, locked, so that two presses start it once.
SELECT coalesce(ended IN ('cut_off', 'set_aside'), false)::boolean AS may, (restarted_at IS NOT NULL)::boolean AS again
FROM bot_runs WHERE id = @id FOR UPDATE;

-- name: CloseToRestart :exec
-- The rows of a run the sweep ended as cut off wait again, as it did not
-- begin, so it is not one to restart or to go on from. Its restarted_at
-- is its ended_at, which no press of a person's is: CountNotBegun tells
-- the two apart by that.
UPDATE bot_runs SET restarted_at = ended_at WHERE id = @id;

-- name: RunGoneOn :one
SELECT EXISTS (SELECT 1 FROM bot_runs WHERE after_id = @id::uuid);

-- name: RestartRun :exec
WITH run AS (
    UPDATE bot_runs SET restarted_at = now() WHERE id = @id
)
UPDATE inbox_rows SET started = false
WHERE id IN (SELECT row_id FROM bot_run_rows WHERE run_id = @id);

-- name: NewGivenTurn :one
-- A turn of no message, which the chat's queries pass over. Its place
-- in the order of messages is past them all.
INSERT INTO bot_chat_turns (org_grn, bot_grn, kind, message_seq)
VALUES (@org_grn, @bot_grn, @kind, 9223372036854775807)
RETURNING id;

-- name: NewGivenRun :one
-- No row for a bot that is placed on no instance any more.
INSERT INTO bot_runs (org_grn, bot_grn, kind, instance_grn, turn_id, task_id, conversation, depth, outside, task_version)
SELECT p.org_grn, p.grn, @kind, p.instance_grn, @turn_id::uuid, sqlc.narg('task_id')::uuid, @conversation::text, @depth::integer, false,
    (SELECT t.version FROM tasks t WHERE t.org_grn = p.org_grn AND t.id = sqlc.narg('task_id')::uuid)
FROM placed_bots p WHERE p.org_grn = @org_grn AND p.grn = @bot_grn AND p.id = grn_id(@bot_grn)
RETURNING id;

-- name: BeginWaitRun :one
-- The run of a turn of a wait, which takes over the task, the mark and
-- the depth, one deeper, of the run that made it. No row for a bot that
-- is placed on no instance any more.
INSERT INTO bot_runs (org_grn, bot_grn, kind, instance_grn, turn_id, task_id, conversation, depth, outside)
SELECT p.org_grn, p.grn, 'wait', p.instance_grn, w.turn_id, m.task_id, sqlc.narg('conversation')::text, m.depth + 1,
    m.outside OR @marked::boolean
FROM bot_waits w JOIN bot_runs m ON m.id = w.run_id
JOIN placed_bots p ON p.org_grn = w.org_grn AND p.grn = w.bot_grn AND p.id = grn_id(w.bot_grn)
WHERE w.turn_id = @turn_id::uuid
RETURNING id, outside;

-- name: WaitMadeIn :one
SELECT m.id, m.task_id, m.conversation, m.begun_at FROM bot_waits w JOIN bot_runs m ON m.id = w.run_id
WHERE w.turn_id = @turn_id::uuid;

-- name: DropWaitTurnsOf :exec
-- Drops the turns that no process began of the waits a run made, and
-- those waits with them.
DELETE FROM bot_chat_turns WHERE id IN (
    SELECT t.id FROM bot_waits w JOIN bot_chat_turns t ON t.id = w.turn_id
    WHERE w.run_id = @run_id::uuid AND t.begun_at IS NULL AND t.completed_at IS NULL
    ORDER BY t.id
    FOR UPDATE OF t
);

-- name: DropWaitsOf :exec
DELETE FROM bot_waits WHERE run_id = @run_id::uuid AND turn_id IS NULL;

-- name: RunsOfTurn :many
SELECT id FROM bot_runs WHERE turn_id = @turn_id::uuid;

-- name: ShareTasksOfWaits :exec
-- The tasks of the waits of a bot that came due and did not begin.
SELECT 1 FROM tasks t
WHERE (t.org_grn, t.id) IN (
    SELECT m.org_grn, m.task_id FROM bot_waits w JOIN bot_runs m ON m.id = w.run_id
    LEFT JOIN bot_chat_turns c ON c.id = w.turn_id
    WHERE w.bot_grn = @bot_grn AND w.message_id IS NULL AND w.at <= now()
      AND (c.id IS NULL OR c.begun_at IS NULL AND c.completed_at IS NULL)
)
ORDER BY t.id
FOR SHARE;

-- name: CopyAskersOfAll :exec
-- Everybody who asked in one run asked in the one that goes on with it
-- from its start.
INSERT INTO bot_run_askers (run_id, who_grn)
SELECT @to_run::uuid, a.who_grn FROM bot_run_askers a WHERE a.run_id = @from_run::uuid
ON CONFLICT DO NOTHING;

-- name: KeepRunRow :exec
INSERT INTO bot_run_rows (run_id, row_id) VALUES (@run_id, @row_id) ON CONFLICT DO NOTHING;

-- name: CopyRunRows :exec
INSERT INTO bot_run_rows (run_id, row_id)
SELECT @to_run::uuid, w.row_id FROM bot_run_rows w WHERE w.run_id = @from_run::uuid
ON CONFLICT DO NOTHING;

-- name: ConversationSoFar :many
-- The runs of one conversation of the bot, as ConversationRuns answers
-- them.
SELECT r.outside,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id AND NOT a.added_midway)::text[] AS askers
FROM bot_runs r
WHERE r.bot_grn = @bot_grn AND r.conversation = @conversation::text
  AND (coalesce(r.ended, '') NOT IN ('not_begun', 'not_chosen') OR r.outside);

-- name: ConversationRuns :many
-- The runs of the latest conversation the bot has had on the task, with
-- who asked in each from its start.
SELECT r.conversation, r.outside,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id AND NOT a.added_midway)::text[] AS askers
FROM bot_runs r
WHERE r.bot_grn = @bot_grn AND (coalesce(r.ended, '') NOT IN ('not_begun', 'not_chosen') OR r.outside)
  AND r.conversation = (
    SELECT l.conversation FROM bot_runs l
    WHERE l.org_grn = @org_grn AND l.bot_grn = @bot_grn AND l.task_id = @task_id::uuid AND l.conversation IS NOT NULL
        AND (coalesce(l.ended, '') NOT IN ('not_begun', 'not_chosen') OR l.outside)
    ORDER BY l.begun_at DESC
    LIMIT 1
);

-- name: LockStartsOf :exec
-- One run at a time begins by itself in an organization, so that the
-- limits are counted right on every replica.
SELECT pg_advisory_xact_lock(hashtextextended('bot_starts ' || @org_grn::text, 0));

-- name: StartsOfOrg :one
-- A run that a desktop did not choose to make counts for who asked alone,
-- so that nobody its owner passes over uses up the bot's starts. A marked
-- one was read from, and counts.
SELECT count(*) AS many, coalesce(min(begun_at), now())::timestamptz AS oldest FROM bot_runs
WHERE bot_runs.org_grn = @org_grn AND kind IN ('given', 'automation', 'wait', 'slack') AND begun_at > now() - interval '1 hour'
  AND split_from IS NULL
  AND (ended IS DISTINCT FROM 'not_chosen' OR outside)
  AND NOT EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
      WHERE w.run_id = bot_runs.id AND i.of_type = 'call');

-- name: StartsOfBot :one
SELECT count(*) AS many, coalesce(min(begun_at), now())::timestamptz AS oldest FROM bot_runs
WHERE bot_grn = @bot_grn AND kind IN ('given', 'automation', 'wait', 'slack') AND begun_at > now() - interval '1 hour'
  AND split_from IS NULL
  AND (ended IS DISTINCT FROM 'not_chosen' OR outside)
  AND NOT EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
      WHERE w.run_id = bot_runs.id AND i.of_type = 'call');

-- name: StartsFromSlack :one
-- The calls of an organization's Slack workspace, of which it has one.
SELECT count(*) AS many, coalesce(min(begun_at), now())::timestamptz AS oldest FROM bot_runs
WHERE org_grn = @org_grn AND kind = 'slack' AND begun_at > now() - interval '1 minute' AND split_from IS NULL;

-- name: StartsOfAsker :one
SELECT count(*) AS many, coalesce(min(r.begun_at), now())::timestamptz AS oldest
FROM bot_runs r JOIN bot_run_askers a ON a.run_id = r.id
WHERE r.bot_grn = @bot_grn AND a.who_grn = @who_grn
  AND r.kind IN ('given', 'automation', 'wait', 'slack') AND r.begun_at > now() - interval '1 hour'
  AND r.split_from IS NULL
  AND NOT EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
      WHERE w.run_id = r.id AND i.of_type = 'call');

-- name: ClaimGivenTurn :one
-- Hands the oldest turn of given work that waited since before and did
-- not begin, spending one of its attempts.
UPDATE bot_chat_turns t SET
    claim_id = @claim_id, claim_holder = @holder, claim_expires_at = now() + @lease::interval, attempts = t.attempts + 1
WHERE t.id = (
    SELECT r.id FROM bot_chat_turns r
    WHERE r.bot_grn = @bot_grn AND r.kind = @kind::text AND r.completed_at IS NULL AND r.stopped_at IS NULL
      AND r.begun_at IS NULL AND r.attempts < @max_attempts
      AND (r.claim_expires_at IS NULL OR r.claim_expires_at <= now())
      AND r.created_at <= now() - @waited::interval
      AND EXISTS (SELECT 1 FROM placed_bots p
          WHERE p.org_grn = r.org_grn AND p.grn = r.bot_grn AND p.id = grn_id(r.bot_grn))
    ORDER BY r.created_at, r.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING t.id, t.org_grn, t.attempts, t.created_at;

-- name: TurnRun :one
-- The run a turn was handed out with last.
SELECT id, task_id, conversation, depth, (ended_at IS NULL)::boolean AS open,
    (stop_at IS NOT NULL OR ended IS NOT DISTINCT FROM 'stopped')::boolean AS told
FROM bot_runs
WHERE turn_id = @turn_id::uuid
ORDER BY (ended_at IS NULL) DESC, begun_at DESC
LIMIT 1;

-- name: TurnAskers :many
-- Who asked in the run the turn of the bot was handed out with last.
SELECT a.who_grn FROM bot_run_askers a
WHERE a.run_id = (
    SELECT r.id FROM bot_runs r JOIN bot_chat_turns c ON c.id = r.turn_id
    WHERE c.id = @turn_id AND c.bot_grn = @bot_grn
    ORDER BY (r.ended_at IS NULL) DESC, r.begun_at DESC
    LIMIT 1
)
ORDER BY a.who_grn;

-- name: MovedOn :one
-- Whether the task of a run carries a mark, or stands otherwise than
-- when the run was made: written, ended, given to another or gone. What a
-- call from Slack said is there, or it was deleted since.
SELECT (CASE WHEN r.kind = 'slack' THEN NOT EXISTS (
        SELECT 1 FROM bot_run_rows o JOIN inbox_rows i ON i.id = o.row_id JOIN slack_words w ON w.call_id = i.of_id
        WHERE o.run_id = r.id)
    ELSE t.id IS NULL OR t.outside IS NOT FALSE OR t.version IS DISTINCT FROM r.task_version END)::boolean
FROM bot_runs r LEFT JOIN tasks t ON t.org_grn = r.org_grn AND t.id = r.task_id
WHERE r.id = @id;

-- name: HasUnbegunTurn :one
SELECT EXISTS (
    SELECT 1 FROM bot_chat_turns
    WHERE bot_grn = @bot_grn AND kind = @kind::text AND completed_at IS NULL AND begun_at IS NULL
)::boolean;

-- name: LockUnbegunByThemselves :many
-- The turns nobody typed that no process began and no person stopped:
-- of one bot, or with none of every bot of the organization.
SELECT id, kind FROM bot_chat_turns
WHERE org_grn = @org_grn AND (sqlc.narg('bot_grn')::text IS NULL OR bot_grn = sqlc.narg('bot_grn')::text)
  AND kind <> 'chat' AND begun_at IS NULL AND completed_at IS NULL AND stopped_at IS NULL
ORDER BY id
FOR UPDATE;

-- name: UnclaimTurn :exec
-- Has a turn wait as though it was not handed out the last time.
UPDATE bot_chat_turns SET claim_id = NULL, claim_holder = NULL, claim_expires_at = NULL,
    attempts = greatest(attempts - CASE WHEN claim_id IS NULL THEN 0 ELSE 1 END, 0)
WHERE id = @id;

-- name: RunRowKinds :many
SELECT i.of_type, count(*) AS many FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
WHERE w.run_id = @run_id
GROUP BY i.of_type;

-- name: UnstartTurnRows :exec
-- The rows of a turn that is taken back wait again.
UPDATE inbox_rows SET started = false WHERE id IN (
    SELECT w.row_id FROM bot_run_rows w JOIN bot_runs r ON r.id = w.run_id WHERE r.turn_id = @turn_id::uuid
);

-- name: DeleteTurnRuns :exec
DELETE FROM bot_runs WHERE turn_id = @turn_id::uuid;

-- name: DeleteGivenTurn :exec
DELETE FROM bot_chat_turns WHERE id = @id AND kind IN ('given', 'slack') AND begun_at IS NULL;

-- name: LockGivenTurn :one
-- Any turn of the bot that was handed out, a person's among them, which
-- given work's ways refuse by its kind.
SELECT org_grn, kind, claim_id, (message_id IS NOT NULL)::boolean AS of_chat, (begun_at IS NOT NULL)::boolean AS begun, (completed_at IS NOT NULL)::boolean AS completed,
    (stopped_at IS NOT NULL)::boolean AS stopped
FROM bot_chat_turns WHERE id = @id AND bot_grn = @bot_grn AND attempts > 0
FOR UPDATE;

-- name: BeginGivenTurn :exec
UPDATE bot_chat_turns SET begun_at = coalesce(begun_at, now()) WHERE id = @id;

-- name: CompleteGivenTurn :exec
UPDATE bot_chat_turns SET completed_at = coalesce(completed_at, now()) WHERE id = @id;

-- name: CutOffGivenTurns :many
-- The bot's process polls between its turns, so one that began and is
-- not done as it polls was cut off. Its run is ended first.
WITH cut AS (
    SELECT id FROM bot_chat_turns
    WHERE bot_grn = @bot_grn AND kind = @kind::text AND begun_at IS NOT NULL AND completed_at IS NULL
    FOR UPDATE SKIP LOCKED
)
SELECT id FROM cut;

-- name: SpentGivenTurns :many
SELECT id FROM bot_chat_turns
WHERE bot_grn = @bot_grn AND kind = @kind::text AND begun_at IS NULL AND completed_at IS NULL
  AND attempts >= @max_attempts AND (claim_expires_at IS NULL OR claim_expires_at <= now())
FOR UPDATE SKIP LOCKED;

-- name: StopLongGivenTurns :exec
UPDATE bot_chat_turns SET stopped_at = now() WHERE id IN (
    SELECT s.id FROM bot_chat_turns s
    WHERE s.kind <> 'chat' AND s.completed_at IS NULL AND s.stopped_at IS NULL AND s.begun_at <= now() - @lasts::interval
    FOR UPDATE SKIP LOCKED
);

-- name: StartRunRows :exec
UPDATE inbox_rows SET started = true WHERE id IN (SELECT row_id FROM bot_run_rows WHERE run_id = @run_id);

-- name: RunFacts :one
-- What a run goes on in, and the link of what it was started on.
SELECT coalesce(r.conversation, '')::text AS conversation,
    EXISTS (SELECT 1 FROM bot_runs b
        WHERE b.bot_grn = r.bot_grn AND b.conversation = r.conversation AND b.ended = 'done')::boolean AS continued,
    coalesce((SELECT i.link || CASE WHEN i.of_type = 'slack_call' THEN '#call=' || i.of_id ELSE '' END FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
        WHERE w.run_id = r.id LIMIT 1), '')::text AS link
FROM bot_runs r WHERE r.id = @id;

-- name: BotsInstanceNamesRuns :one
-- Whether the instance the bot is placed on names its runs.
SELECT EXISTS (
    SELECT 1 FROM placed_bots p JOIN bot_run_places n ON n.instance_grn = p.instance_grn
    WHERE p.grn = @bot_grn::text AND p.id = grn_id(@bot_grn::text)
)::boolean;

-- name: ShareWaitingTasks :exec
-- The tasks of the turns of given work that did not begin.
SELECT 1 FROM tasks t
WHERE (t.org_grn, t.id) IN (
    SELECT r.org_grn, r.task_id FROM bot_chat_turns c JOIN bot_runs r ON r.turn_id = c.id
    WHERE c.bot_grn = @bot_grn AND c.kind = 'given' AND c.completed_at IS NULL AND c.begun_at IS NULL
)
ORDER BY t.id
FOR SHARE;

-- name: RunsToRecheck :many
-- The runs whose askers are asked again: every one that runs and was not
-- told to stop, but an owner's own, whose bot is on their computer.
SELECT id, org_grn, bot_grn FROM bot_runs
WHERE ended_at IS NULL AND stop_at IS NULL AND kind <> 'owner' AND id > @after
ORDER BY id
LIMIT @most;

-- name: RunsAskedBy :many
-- The runs of an organization that who_grn asked in and that were not
-- told to stop, but an owner's own.
SELECT r.id FROM bot_runs r JOIN bot_run_askers a ON a.run_id = r.id
WHERE r.org_grn = @org_grn AND a.who_grn = @who_grn AND r.ended_at IS NULL AND r.stop_at IS NULL AND r.kind <> 'owner'
ORDER BY r.split_from IS NOT NULL, r.id;

-- name: TurnToStop :one
SELECT turn_id FROM bot_runs WHERE id = @id AND ended_at IS NULL AND stop_at IS NULL;

-- name: LockRunToStop :one
SELECT id FROM bot_runs WHERE id = @id AND ended_at IS NULL AND stop_at IS NULL FOR UPDATE;

-- name: LockTurnToStop :one
-- The turn of a run, handed out or not.
SELECT kind, (begun_at IS NOT NULL)::boolean AS begun, (completed_at IS NOT NULL)::boolean AS completed,
    (stopped_at IS NOT NULL)::boolean AS stopped
FROM bot_chat_turns WHERE id = @id
FOR UPDATE;

-- name: RunHasRows :one
-- Whether it can start on its rows again. What a call from Slack said may
-- be deleted since.
SELECT EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id WHERE w.run_id = @id
    AND (i.of_type <> 'slack_call' OR EXISTS (SELECT 1 FROM slack_words s WHERE s.call_id = i.of_id)));

-- name: RunRows :many
SELECT row_id FROM bot_run_rows WHERE run_id = @run_id ORDER BY row_id;

-- name: NewDeskRun :one
-- Given work at a desktop: a run of its session, and no turn.
INSERT INTO bot_runs (org_grn, bot_grn, kind, session_id, request_id, after_id, outside, task_id, conversation, depth,
    task_version, renewed_at)
SELECT @org_grn, @bot_grn, 'given', @session_id::uuid, @request_id::uuid, sqlc.narg('after_id'), @outside, @task_id::uuid,
    @conversation::text, @depth::integer, t.version, now()
FROM tasks t WHERE t.org_grn = @org_grn AND t.id = @task_id::uuid
RETURNING id;

-- name: ChainBegunAt :one
-- When the first of the runs that id goes on in place of, or is split
-- from, began.
WITH RECURSIVE chain AS (
    SELECT s.begun_at, coalesce(s.after_id, s.split_from) AS before_id FROM bot_runs s WHERE s.id = @id
    UNION ALL
    SELECT r.begun_at, coalesce(r.after_id, r.split_from) FROM bot_runs r JOIN chain c ON r.id = c.before_id
)
SELECT min(begun_at)::timestamptz FROM chain;

-- name: ShareOrg :exec
SELECT 1 FROM orgs WHERE grn = @org_grn FOR SHARE;

-- name: StopLongDeskRuns :exec
-- Given work at a desktop lasts as long as a turn of it does, from the
-- first of the runs that went on in each other's place or were split
-- off.
WITH RECURSIVE chain AS (
    SELECT s.id, s.begun_at, coalesce(s.after_id, s.split_from) AS before_id FROM bot_runs s
    WHERE s.kind = 'given' AND s.session_id IS NOT NULL AND s.ended_at IS NULL AND s.stop_at IS NULL
    UNION ALL
    SELECT c.id, r.begun_at, coalesce(r.after_id, r.split_from) FROM bot_runs r JOIN chain c ON r.id = c.before_id
)
UPDATE bot_runs SET stop_at = now()
WHERE id IN (
    SELECT q.id FROM bot_runs q
    WHERE q.id IN (SELECT c.id FROM chain c GROUP BY c.id HAVING min(c.begun_at) <= now() - @lasts::interval)
      AND q.ended_at IS NULL AND q.stop_at IS NULL
    ORDER BY q.begun_at
    LIMIT @max
    FOR UPDATE SKIP LOCKED
);

-- name: LockRunToEnd :one
SELECT kind, coalesce(ended, '')::text AS ended, (stop_at IS NOT NULL)::boolean AS told,
    (restarted_at IS NOT NULL OR EXISTS (SELECT 1 FROM bot_runs n WHERE n.after_id = r.id))::boolean AS gone_on,
    EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
        WHERE w.run_id = r.id AND i.of_type = 'call')::boolean AS of_call
FROM bot_runs r
WHERE r.id = @id AND r.bot_grn = @bot_grn AND r.session_id = @session_id::uuid
FOR UPDATE;

-- name: CountNotBegun :one
-- The other runs of any row of this one that did not begin since a person
-- last restarted that row.
SELECT count(DISTINCT r.id) FROM bot_run_rows mine
JOIN bot_run_rows w ON w.row_id = mine.row_id AND w.run_id <> mine.run_id
JOIN bot_runs r ON r.id = w.run_id
    AND (r.ended = 'not_begun' OR r.ended = 'cut_off' AND r.restarted_at = r.ended_at)
WHERE mine.run_id = @run_id AND NOT EXISTS (
    SELECT 1 FROM bot_run_rows o JOIN bot_runs p ON p.id = o.run_id
    WHERE o.row_id = mine.row_id AND p.restarted_at >= r.begun_at AND p.restarted_at <> p.ended_at);

-- name: UnstartRunRows :exec
UPDATE inbox_rows SET started = false WHERE id IN (SELECT row_id FROM bot_run_rows WHERE run_id = @run_id);

-- The rows a computer names, held, with the run that asked where one is
-- of a call.
-- name: NamedRows :many
-- Of a row of a call, open is that the run that asked has not ended,
-- and over that no run can follow it: it was told to stop or is kept no
-- longer.
SELECT i.of_type, i.started, (i.done_at IS NOT NULL)::boolean AS put_away, c.run_id,
    (r.id IS NULL OR r.stop_at IS NOT NULL)::boolean AS over,
    (r.id IS NOT NULL AND r.ended_at IS NULL)::boolean AS open,
    coalesce(r.conversation, '')::text AS conversation, r.task_id
FROM inbox_rows i
LEFT JOIN connection_calls c ON i.of_type = 'call' AND c.org_grn = i.org_grn AND c.id = i.of_id
LEFT JOIN bot_runs r ON r.id = c.run_id
WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.id = ANY(@ids::uuid[])
ORDER BY i.id
FOR UPDATE OF i;

-- name: CloseCallRows :exec
-- Rows of calls that can start nothing wait no more.
UPDATE inbox_rows SET started = true WHERE id = ANY(@ids::uuid[]) AND of_type = 'call';

-- name: CountWaitingCallRows :one
-- The rows of the run's calls that have started nothing.
SELECT count(*) FROM connection_calls c
JOIN inbox_rows i ON i.owner_grn = c.bot_grn AND i.of_type = 'call' AND i.of_id = c.id
WHERE c.run_id = @run_id AND NOT i.started AND i.done_at IS NULL;

-- name: RowsInOpenRun :one
SELECT EXISTS (
    SELECT 1 FROM bot_run_rows w JOIN bot_runs r ON r.id = w.run_id
    WHERE w.row_id = ANY(@ids::uuid[]) AND r.ended_at IS NULL
)::boolean;

-- name: RunsOfConversation :many
-- The run, every run of its conversation, and every run garam knows to
-- go with one of those: the one it went on in place of or that went on in
-- place of it, and the one whose calls it was begun for or that was begun
-- for its calls; with who asked in each from its start.
WITH RECURSIVE family AS (
    SELECT s.id FROM bot_runs s
    WHERE s.id = @id OR s.bot_grn = @bot_grn AND s.conversation = @conversation::text
    UNION
    SELECT l.id FROM family f
    CROSS JOIN LATERAL (
        SELECT a.after_id AS id FROM bot_runs a WHERE a.id = f.id
        UNION ALL
        SELECT n.id FROM bot_runs n WHERE n.after_id = f.id
        UNION ALL
        SELECT c.run_id FROM bot_run_rows w
        JOIN inbox_rows i ON i.id = w.row_id AND i.of_type = 'call'
        JOIN connection_calls c ON c.id = i.of_id
        WHERE w.run_id = f.id
        UNION ALL
        SELECT w.run_id FROM connection_calls c
        JOIN inbox_rows i ON i.owner_grn = c.bot_grn AND i.of_type = 'call' AND i.of_id = c.id
        JOIN bot_run_rows w ON w.row_id = i.id
        WHERE c.run_id = f.id
    ) l
    WHERE l.id IS NOT NULL
)
SELECT r.outside, r.depth,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id AND NOT a.added_midway)::text[] AS askers
FROM family f JOIN bot_runs r ON r.id = f.id AND r.bot_grn = @bot_grn
WHERE r.id = @id OR coalesce(r.ended, '') NOT IN ('not_begun', 'not_chosen') OR r.outside;

-- name: NewFollowRun :one
-- A run of the session that takes after from_run, and no turn.
INSERT INTO bot_runs (org_grn, bot_grn, kind, session_id, request_id, after_id, outside, by_person, task_id,
    conversation, depth, task_version, renewed_at)
SELECT r.org_grn, r.bot_grn, r.kind, @session_id::uuid, @request_id::uuid, sqlc.narg('after_id'), @outside, r.by_person,
    r.task_id, NULLIF(@conversation::text, ''), @depth::integer,
    (SELECT t.version FROM tasks t WHERE t.org_grn = r.org_grn AND t.id = r.task_id), now()
FROM bot_runs r WHERE r.id = @from_run
RETURNING id;

-- name: AskingRun :many
-- The run whose calls the run was begun for, and whether it goes on in
-- that one's conversation.
SELECT a.id, (a.conversation IS NOT DISTINCT FROM r.conversation)::boolean AS continued
FROM bot_runs r
JOIN bot_run_rows w ON w.run_id = r.id
JOIN inbox_rows i ON i.id = w.row_id AND i.of_type = 'call'
JOIN connection_calls c ON c.id = i.of_id
JOIN bot_runs a ON a.id = c.run_id
WHERE r.id = @run_id
LIMIT 1;

-- name: SplitSource :one
-- A run of the session, for another to be split from, and whether it
-- may: one of given work that was not split itself, that stands or whose
-- work went on, and that was not told to stop. It is locked, so that a
-- stop of it reaches what is split from it.
SELECT r.task_id, (r.kind = 'given' AND r.split_from IS NULL AND r.stop_at IS NULL
    AND (r.ended_at IS NULL AND r.renewed_at > now() - @renew_within::interval
        OR r.ended IS NOT NULL AND r.ended IN ('done', 'failed', 'stopped')))::boolean AS may
FROM bot_runs r
WHERE r.id = @id AND r.bot_grn = @bot_grn AND r.session_id = @session_id::uuid
FOR UPDATE;

-- name: NewSplitRun :one
-- A run split from source: everything of who it is for is what is kept of
-- source. It is marked where any run of the conversation is.
INSERT INTO bot_runs (org_grn, bot_grn, kind, session_id, request_id, split_from, outside, task_id, conversation, depth,
    task_version, renewed_at)
SELECT s.org_grn, s.bot_grn, s.kind, s.session_id, @request_id::uuid, s.id, s.outside OR @outside::boolean
        OR EXISTS (SELECT 1 FROM bot_runs c WHERE c.bot_grn = s.bot_grn AND c.conversation = s.conversation AND c.outside),
    s.task_id,
    s.conversation, s.depth, s.task_version, now()
FROM bot_runs s WHERE s.id = @source::uuid
RETURNING id;

-- name: TaskRunStarts :many
-- The runs that stand on the tasks and that nobody typed. One handed to
-- a bot of a cluster is starting until its process begins on the turn.
SELECT r.task_id, (r.turn_id IS NOT NULL AND t.begun_at IS NULL)::boolean AS starting,
    coalesce(t.begun_at, r.begun_at)::timestamptz AS since
FROM bot_runs r LEFT JOIN bot_chat_turns t ON t.id = r.turn_id
WHERE r.org_grn = @org_grn AND r.task_id = ANY(@tasks::uuid[]) AND r.ended_at IS NULL
    AND r.kind IN ('given', 'automation', 'wait');

-- name: TaskRowStarts :many
-- What waits to start a bot of the organization on the tasks: since
-- when, until when a limit holds it, and whether a bot of a cluster,
-- which takes one turn at a time, is at other work.
SELECT i.task_id, i.owner_grn, min(i.at)::timestamptz AS since,
    (max(i.limit_until) FILTER (WHERE i.limit_until > now()))::timestamptz AS until,
    EXISTS (SELECT 1 FROM bot_runs r
        WHERE r.bot_grn = i.owner_grn AND r.instance_grn IS NOT NULL AND r.ended_at IS NULL)::boolean AS busy
FROM inbox_rows i
WHERE i.org_grn = @org_grn::text AND i.task_id = ANY(@tasks::uuid[]) AND i.kind = 'task'
    AND NOT i.started AND i.gone_at IS NULL AND i.done_at IS NULL
    AND (EXISTS (SELECT 1 FROM placed_bots p WHERE p.org_grn = i.org_grn AND p.grn = i.owner_grn)
        OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = i.org_grn AND b.grn = i.owner_grn))
GROUP BY i.task_id, i.owner_grn;
