-- Tasks as the base keeps them (ADR-0467 decisions 4 to 8, ADR-0470).
-- What a task says is sealed in head, text and said.

-- name: LockTaskNames :exec
-- The lock a member's removal and every step on a seat hold, taken before
-- any row by a write that names somebody, so that who it names is read as
-- it stands when the write lands.
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

-- name: HoldTaskOrg :exec
-- Held by every write before its task, so that a deletion of the
-- organization, which holds its row and then its tasks, waits for the
-- write instead of meeting it in a circle.
SELECT 1 FROM orgs WHERE grn = @org_grn FOR KEY SHARE;

-- name: FirstMove :one
SELECT m.id, m.at, m.said, m.key_version FROM task_moves m
WHERE m.org_grn = @org_grn AND m.task_id = @task_id
ORDER BY m.seq
LIMIT 1;

-- name: LockTask :one
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside, made_in FROM tasks
WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: ShareTask :one
-- Holds a task as it is while it is read.
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside, made_in FROM tasks
WHERE org_grn = @org_grn AND id = @id FOR SHARE;

-- name: SeeTask :one
-- ShareTask where the transaction reads at one instant, which needs no
-- hold.
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside, made_in FROM tasks
WHERE org_grn = @org_grn AND id = @id;

-- name: InsertTask :exec
INSERT INTO tasks (org_grn, id, head, text, key_version, made_in)
VALUES (@org_grn, @id, @head, @text, @key_version, sqlc.narg('made_in'));

-- name: UpdateTask :exec
-- Both sealed columns are written, since a row names one key version.
UPDATE tasks SET version = version + 1, moved_at = CASE WHEN @moved::boolean THEN now() ELSE moved_at END,
    done_at = CASE WHEN @done::boolean THEN coalesce(done_at, now()) END,
    head = @head, text = @text, key_version = @key_version
WHERE org_grn = @org_grn AND id = @id;

-- name: TaskMadeBy :one
SELECT coalesce(by_grn, '')::text FROM task_changes WHERE org_grn = @org_grn AND task_id = @task_id AND version = 1;

-- name: TaskAskedBy :one
-- Whoever asked for a task, where that shows without opening it: a
-- person asks for their own. A bot's asker is in the sealed head alone.
SELECT coalesce(by_grn, '')::text FROM task_changes
WHERE org_grn = @org_grn AND task_id = @task_id AND version = 1 AND via = 'person';

-- name: InsertChange :exec
INSERT INTO task_changes (org_grn, task_id, version, by_grn, via, errand_id, parts, asked_for)
SELECT t.org_grn, t.id, t.version, @by_grn, @via, sqlc.narg('errand_id'), @parts::text[], sqlc.narg('asked_for')::text[]
FROM tasks t WHERE t.org_grn = @org_grn AND t.id = @id;

-- name: Party :one
-- Who the principal is in the organization, active alone.
SELECT p.grn, coalesce(p.owner_grn, '')::text AS owner_grn, p.bot FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.grn = @who AND p.active
LIMIT 1;

-- name: AskerParty :one
-- [Party] for one who asked for a bot's work: a bot whose owner switched
-- it off is nobody that may be named.
SELECT p.grn, coalesce(p.owner_grn, '')::text AS owner_grn, p.bot FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.grn = @who AND p.active
  AND NOT EXISTS (SELECT 1 FROM bot_switch_offs o WHERE o.bot_grn = p.grn)
LIMIT 1;

-- name: SeatParty :one
-- The bot in a seat and its owner, '' for each while the seat is empty.
SELECT coalesce(b.grn, '')::text AS bot_grn, coalesce(b.owner_grn, '')::text AS owner_grn
FROM bot_seats s LEFT JOIN registered_bots b ON b.grn = s.bot_grn
WHERE s.org_grn = @org_grn AND s.grn = @who AND NOT s.provisional;

-- name: TaskPeople :many
-- Who is in the task, each with their owner where they are a personal bot.
SELECT p.who_grn, p.reader, coalesce(b.owner_grn, '')::text AS owner_grn
FROM task_people p
LEFT JOIN registered_bots b ON b.grn = p.who_grn AND b.org_grn = p.org_grn AND b.state = 'active'
WHERE p.org_grn = @org_grn AND p.task_id = @task_id
ORDER BY p.who_grn;

-- name: TasksAllAreIn :many
-- The tasks each of whom is in, by a row of their own or as the owner of
-- a bot that has one. whom names each once; there are none for nobody.
-- The rows to look for are read first, so that the tasks' people are
-- read by who they are.
WITH stands AS (
    SELECT w.who AS who_grn, w.who FROM unnest(@whom::text[]) AS w (who)
    UNION ALL
    SELECT b.grn, b.owner_grn FROM registered_bots b
    WHERE b.org_grn = @org_grn AND b.owner_grn = ANY(@whom::text[]) AND b.state = 'active'
)
SELECT p.task_id FROM stands s
JOIN task_people p ON p.who_grn = s.who_grn AND p.org_grn = @org_grn
GROUP BY p.task_id
HAVING count(DISTINCT s.who) = cardinality(@whom::text[]);

-- name: DropFormerParties :exec
DELETE FROM task_people
WHERE org_grn = @org_grn AND task_id = @task_id AND NOT asked AND NOT reader AND NOT (who_grn = ANY(@parties::text[]));

-- name: MarkParties :exec
UPDATE task_people SET party = who_grn = ANY(@parties::text[])
WHERE org_grn = @org_grn AND task_id = @task_id;

-- name: AddParties :exec
INSERT INTO task_people (org_grn, task_id, who_grn, party)
SELECT @org_grn, @task_id, who, true FROM unnest(@parties::text[]) AS who
ON CONFLICT (org_grn, task_id, who_grn) DO UPDATE SET party = true;

-- name: AddAsked :exec
INSERT INTO task_people (org_grn, task_id, who_grn, asked) VALUES (@org_grn, @task_id, @who_grn, true)
ON CONFLICT (org_grn, task_id, who_grn) DO UPDATE SET asked = true;

-- name: InsertMove :exec
INSERT INTO task_moves (org_grn, task_id, id, by_grn, errand_id, said, key_version)
VALUES (@org_grn, @task_id, @id, @by_grn, sqlc.narg('errand_id'), @said, @key_version);

-- name: HasMove :one
SELECT EXISTS (SELECT 1 FROM task_moves WHERE org_grn = @org_grn AND task_id = @task_id AND id = @id);

-- name: ListMoves :many
-- The latest first, from before the move after names where it names one.
SELECT m.id, m.by_grn, m.at, m.said, m.key_version FROM task_moves m
WHERE m.org_grn = @org_grn AND m.task_id = @task_id
  AND (sqlc.narg(after)::uuid IS NULL OR m.seq < (
      SELECT a.seq FROM task_moves a
      WHERE a.org_grn = @org_grn AND a.task_id = @task_id AND a.id = sqlc.narg(after)::uuid))
ORDER BY m.seq DESC
LIMIT @most;

-- name: MovesSince :many
SELECT m.id, m.by_grn, m.at, m.said, m.key_version FROM task_moves m
WHERE m.org_grn = @org_grn AND m.task_id = @task_id AND m.at >= @since
ORDER BY m.seq;

-- name: InsertQuestion :exec
INSERT INTO task_questions (org_grn, task_id, id, by_grn, said, key_version)
VALUES (@org_grn, @task_id, @id, @by_grn, @said, @key_version);

-- name: WithdrawQuestions :exec
UPDATE task_questions SET withdrawn_at = now()
WHERE org_grn = @org_grn AND task_id = @task_id AND id = ANY(@ids::uuid[]);

-- name: WithdrawQuestionsOfGone :execrows
-- Takes back the open questions of those who are no longer in the task,
-- an owner of a bot in it being in it too.
UPDATE task_questions q SET withdrawn_at = now()
WHERE q.org_grn = @org_grn AND q.task_id = @task_id AND q.withdrawn_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM task_answers a WHERE a.question_id = q.id)
  AND NOT EXISTS (
    SELECT 1 FROM task_people p
    LEFT JOIN registered_bots b ON b.grn = p.who_grn AND b.org_grn = p.org_grn AND b.state = 'active'
    WHERE p.org_grn = q.org_grn AND p.task_id = q.task_id
      AND (p.who_grn = q.by_grn OR b.owner_grn = q.by_grn));

-- name: InsertAnswer :exec
INSERT INTO task_answers (org_grn, task_id, question_id, by_grn, said, key_version)
VALUES (@org_grn, @task_id, @question_id, @by_grn, @said, @key_version);

-- name: DeleteTask :exec
DELETE FROM tasks WHERE org_grn = @org_grn AND id = @id;

-- name: PartsSince :many
-- The parts written after a version.
SELECT DISTINCT unnest(parts)::text FROM task_changes
WHERE org_grn = @org_grn AND task_id = @task_id AND version > @version;

-- name: MergeChange :execrows
-- Makes the row of the version before take the task's new one, where it
-- is the same writer's and both write words alone (ADR-0470 decision 5).
UPDATE task_changes c SET version = t.version, at = now(),
    parts = ARRAY(SELECT DISTINCT p FROM unnest(c.parts || @parts::text[]) AS p ORDER BY p)
FROM tasks t
WHERE t.org_grn = @org_grn AND t.id = @id AND c.org_grn = t.org_grn AND c.task_id = t.id
  AND c.version = t.version - 1 AND c.by_grn = @by_grn AND c.via = @via
  AND c.asked_for IS NOT DISTINCT FROM sqlc.narg('asked_for')::text[]
  AND c.parts <@ ARRAY['title', 'text', 'due', 'links']::text[];

-- name: InsertLink :exec
INSERT INTO task_links (org_grn, task_id, service, target, locator)
VALUES (@org_grn, @task_id, @service, @target, @locator);

-- name: DeleteLink :exec
DELETE FROM task_links
WHERE org_grn = @org_grn AND task_id = @task_id AND target = @target AND locator = @locator;

-- name: DropFormerReaders :exec
DELETE FROM task_people
WHERE org_grn = @org_grn AND task_id = @task_id AND NOT party AND NOT asked AND NOT (who_grn = ANY(@readers::text[]));

-- name: MarkReaders :exec
UPDATE task_people SET reader = who_grn = ANY(@readers::text[])
WHERE org_grn = @org_grn AND task_id = @task_id;

-- name: AddReaders :exec
INSERT INTO task_people (org_grn, task_id, who_grn, reader)
SELECT @org_grn, @task_id, who, true FROM unnest(@readers::text[]) AS who
ON CONFLICT (org_grn, task_id, who_grn) DO UPDATE SET reader = true;

-- name: GetComment :one
SELECT id, by_grn, at, edited_at, said, key_version, seq, coalesce(outside, true)::boolean AS outside FROM task_comments
WHERE org_grn = @org_grn AND task_id = @task_id AND id = @id;

-- name: ListComments :many
-- The first first, from those after the place after, which holds once
-- the comment at it is deleted.
SELECT id, by_grn, at, edited_at, said, key_version, seq, coalesce(outside, true)::boolean AS outside FROM task_comments
WHERE org_grn = @org_grn AND task_id = @task_id AND seq > @after::bigint
ORDER BY seq
LIMIT @most;

-- name: InsertComment :exec
INSERT INTO task_comments (org_grn, task_id, id, by_grn, errand_id, said, key_version)
VALUES (@org_grn, @task_id, @id, @by_grn, sqlc.narg('errand_id'), @said, @key_version);

-- name: UpdateComment :exec
UPDATE task_comments SET said = @said, key_version = @key_version, edited_at = now()
WHERE org_grn = @org_grn AND task_id = @task_id AND id = @id;

-- name: DeleteComment :exec
DELETE FROM task_comments WHERE org_grn = @org_grn AND task_id = @task_id AND id = @id;

-- name: AddInboxRows :exec
-- A row of the Inbox for each of whom that is a member or an active bot
-- of the organization. One who has a row of the thing keeps it.
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, task_id, of_type, of_id)
SELECT w.who, @org_grn::text, 'task', @link::text, @task_id::uuid, @of_type::text, @of_id::uuid
FROM unnest(@whom::text[]) AS w (who)
WHERE EXISTS (SELECT 1 FROM cowork_parties p WHERE p.org_grn = @org_grn::text AND p.grn = w.who AND p.active)
ON CONFLICT (owner_grn, org_grn, task_id, of_type, of_id) DO NOTHING;

-- name: ExportTasks :many
SELECT id FROM tasks WHERE org_grn = @org_grn AND id > @after ORDER BY id LIMIT @most;

-- name: TasksMoved :one
SELECT moved_at IS NOT NULL FROM task_moving WHERE org_grn = @org_grn;

-- name: ListOpenHeads :many
-- The open tasks that name who, or with reader those who was added to
-- read and is no party of.
SELECT t.id, t.moved_at, t.head, t.key_version FROM task_people p
JOIN tasks t ON t.org_grn = p.org_grn AND t.id = p.task_id
WHERE p.who_grn = @who AND p.org_grn = @org_grn AND t.done_at IS NULL
    AND CASE WHEN @reader::boolean THEN p.reader AND NOT p.party ELSE p.party END
    AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]));

-- name: ListSeatedHeads :many
-- The open tasks that name one of whom as a party, each once, in the
-- order of their IDs.
SELECT t.id, t.moved_at, t.head, t.key_version FROM tasks t
WHERE t.org_grn = @org_grn AND t.done_at IS NULL AND EXISTS (
    SELECT 1 FROM task_people p
    WHERE p.org_grn = t.org_grn AND p.task_id = t.id AND p.party AND p.who_grn = ANY(@whom::text[]))
ORDER BY t.id;

-- name: ListSeatedFor :many
-- The open tasks viewer is in that name one of whom as a party, the latest
-- moved first, after a place. No head is read.
SELECT t.id, t.moved_at FROM tasks t
WHERE t.org_grn = @org_grn AND t.done_at IS NULL
    AND EXISTS (SELECT 1 FROM task_people v
        WHERE v.org_grn = t.org_grn AND v.task_id = t.id AND v.who_grn = @viewer::text)
    AND EXISTS (SELECT 1 FROM task_people p
        WHERE p.org_grn = t.org_grn AND p.task_id = t.id AND p.party AND p.who_grn = ANY(@whom::text[]))
    AND (sqlc.narg('after_at')::timestamptz IS NULL
        OR t.moved_at < sqlc.narg('after_at') OR t.moved_at = sqlc.narg('after_at') AND t.id > sqlc.narg('after_id')::uuid)
ORDER BY t.moved_at DESC, t.id
LIMIT @max;

-- name: AnsweringMember :one
-- The active member who answers for who: themselves, or the owner of the
-- bot it is.
SELECT m.user_grn FROM org_members m
WHERE m.org_grn = @org_grn AND m.suspended_at IS NULL AND m.user_grn = coalesce(
    (SELECT r.owner_grn FROM registered_bots r WHERE r.org_grn = @org_grn AND r.grn = @who::text),
    (SELECT p.owner_grn FROM personal_bots p WHERE p.grn = @who::text),
    @who::text);

-- name: Unconfirm :exec
UPDATE tasks SET confirmed_by = NULL, confirmed_version = NULL
WHERE org_grn = @org_grn AND id = @id;

-- name: OpenAskers :many
-- Who asked each open question of the tasks given.
SELECT q.task_id, q.by_grn FROM task_questions q
WHERE q.org_grn = @org_grn AND q.task_id = ANY(@ids::uuid[]) AND q.withdrawn_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM task_answers a WHERE a.question_id = q.id);

-- name: ListDone :many
-- The done tasks of the same, the latest done first, from after the one
-- the place names.
SELECT t.id FROM task_people p
JOIN tasks t ON t.org_grn = p.org_grn AND t.id = p.task_id
WHERE p.who_grn = @who AND p.org_grn = @org_grn AND t.done_at IS NOT NULL
    AND CASE WHEN @reader::boolean THEN p.reader AND NOT p.party ELSE p.party END
    AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.done_at >= sqlc.narg('from_at')::timestamptz)
    AND (sqlc.narg('to_at')::timestamptz IS NULL OR t.done_at < sqlc.narg('to_at')::timestamptz)
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR t.done_at < sqlc.narg('after_at')::timestamptz
        OR (t.done_at = sqlc.narg('after_at')::timestamptz AND t.id > sqlc.narg('after_id')::uuid))
    AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]))
ORDER BY t.done_at DESC, t.id
LIMIT @most;

-- name: CountDone :one
SELECT count(*) FROM (
    SELECT 1 FROM task_people p
    JOIN tasks t ON t.org_grn = p.org_grn AND t.id = p.task_id
    WHERE p.who_grn = @who AND p.org_grn = @org_grn AND t.done_at IS NOT NULL
        AND CASE WHEN @reader::boolean THEN p.reader AND NOT p.party ELSE p.party END
        AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.done_at >= sqlc.narg('from_at')::timestamptz)
        AND (sqlc.narg('to_at')::timestamptz IS NULL OR t.done_at < sqlc.narg('to_at')::timestamptz)
        AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]))
    LIMIT @most
) AS done;

-- name: ListLinking :many
-- The tasks that link target and that who is in: by a row of their own,
-- or as the owner of a bot that has one.
SELECT t.id FROM tasks t
WHERE t.org_grn = @org_grn
    AND EXISTS (SELECT 1 FROM task_links l WHERE l.org_grn = t.org_grn AND l.task_id = t.id AND l.target = @target)
    AND EXISTS (SELECT 1 FROM task_people p
        LEFT JOIN registered_bots b ON b.grn = p.who_grn AND b.org_grn = p.org_grn AND b.state = 'active'
        WHERE p.org_grn = t.org_grn AND p.task_id = t.id AND (p.who_grn = @who OR b.owner_grn = @who))
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR t.moved_at < sqlc.narg('after_at')::timestamptz
        OR (t.moved_at = sqlc.narg('after_at')::timestamptz AND t.id > sqlc.narg('after_id')::uuid))
    AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]))
ORDER BY t.moved_at DESC, t.id
LIMIT @most;

-- name: ListInboxTasks :many
-- The tasks one has rows of, that of the newest row first, from after
-- the place given.
SELECT task_id, max(at)::timestamptz AS last_at FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id IS NOT NULL
    AND (done_at IS NOT NULL) = @done::boolean
    AND (NOT @unread::boolean OR read_at IS NULL)
    AND (NOT @held::boolean OR task_id = ANY(@among::uuid[]))
    AND (sqlc.narg('started')::boolean IS NULL OR (started OR gone_at IS NOT NULL) = sqlc.narg('started')::boolean)
GROUP BY task_id
HAVING sqlc.narg('after_at')::timestamptz IS NULL OR max(at) < sqlc.narg('after_at')::timestamptz
    OR (max(at) = sqlc.narg('after_at')::timestamptz AND task_id > sqlc.narg('after_id')::uuid)
ORDER BY max(at) DESC, task_id
LIMIT @most;

-- name: ListInboxLatest :many
-- The latest most rows of each of the tasks, the newest first.
SELECT id, task_id, of_type, of_id, at, read_at, done_at, later, started FROM (
    SELECT i.id, i.task_id, i.of_type, i.of_id, i.at, i.read_at, i.done_at, i.later,
        (i.started OR i.gone_at IS NOT NULL)::boolean AS started,
        row_number() OVER (PARTITION BY i.task_id ORDER BY i.at DESC, i.id) AS nth
    FROM inbox_rows i
    WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.task_id = ANY(@tasks::uuid[])
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
        AND (sqlc.narg('started')::boolean IS NULL
            OR (i.started OR i.gone_at IS NOT NULL) = sqlc.narg('started')::boolean)
) latest
WHERE nth <= @most::bigint
ORDER BY at DESC, id;

-- name: ListInboxOfTask :many
-- The rows of one task, the newest first, from after the place given.
SELECT id, task_id, of_type, of_id, at, read_at, done_at, later,
    (started OR gone_at IS NOT NULL)::boolean AS started FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id = @task_id
    AND (done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR read_at IS NULL)
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR at < sqlc.narg('after_at')::timestamptz
        OR (at = sqlc.narg('after_at')::timestamptz AND id > sqlc.narg('after_id')::uuid))
    AND (NOT @held::boolean OR task_id = ANY(@among::uuid[]))
    AND (sqlc.narg('started')::boolean IS NULL OR (started OR gone_at IS NOT NULL) = sqlc.narg('started')::boolean)
ORDER BY at DESC, id
LIMIT @most;

-- name: ListInboxWaiting :many
-- The rows of moves that may wait for their reader: of an open task,
-- neither put away nor put off.
SELECT i.id, i.task_id, i.of_type, i.of_id, i.at, i.read_at, i.done_at, i.later,
    (i.started OR i.gone_at IS NOT NULL)::boolean AS started FROM inbox_rows i
JOIN tasks t ON t.org_grn = i.org_grn AND t.id = i.task_id
WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.of_type = 'move' AND i.done_at IS NULL
    AND (i.later IS NULL OR i.later <= now()) AND t.done_at IS NULL
    AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]))
ORDER BY i.task_id;

-- name: ListInboxPutOff :many
-- The tasks with a row put off whose time has not come.
SELECT DISTINCT task_id FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id IS NOT NULL AND done_at IS NULL
    AND later > now();

-- name: CountInboxUnread :one
SELECT count(*) FROM inbox_rows
WHERE owner_grn = @who AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '') AND gone_at IS NULL AND (kind NOT IN ('mail', 'slack') OR of_type = 'direct') AND of_type <> 'email_send' AND read_at IS NULL AND done_at IS NULL
    AND (@company::boolean OR kind <> 'company' AND of_type NOT IN ('email_stop', 'email_domain')) AND (later IS NULL OR later <= now())
    AND (NOT @held::boolean OR task_id = ANY(@among::uuid[]) OR task_id IS NULL AND @links::boolean);

-- name: ActiveParties :many
SELECT grn FROM cowork_parties WHERE org_grn = @org_grn AND grn = ANY(@whom::text[]) AND active;

-- name: LockInboxRows :many
-- The rows of one's own among ids, of the organization where one is
-- named.
SELECT id, coalesce(org_grn, '')::text AS org_grn, task_id,
    (CASE WHEN of_type IN ('email_stop', 'email_domain') THEN 'company' ELSE of_type END)::text AS of_type, of_id
FROM inbox_rows
WHERE owner_grn = @who AND (kind <> 'mail' OR of_type = 'direct') AND of_type <> 'email_send' AND id = ANY(@ids::uuid[]) AND gone_at IS NULL
    AND (@org_grn::text = '' OR org_grn = @org_grn::text OR org_grn IS NULL)
ORDER BY id
FOR UPDATE;

-- name: MarkInboxRows :exec
UPDATE inbox_rows SET
    read_at = CASE WHEN sqlc.narg('read')::boolean IS NULL THEN read_at
        WHEN sqlc.narg('read')::boolean THEN COALESCE(read_at, now()) END,
    done_at = CASE WHEN sqlc.narg('done')::boolean IS NULL THEN done_at
        WHEN sqlc.narg('done')::boolean THEN COALESCE(done_at, now()) END,
    later = CASE WHEN @put_off::boolean THEN sqlc.narg('later')::timestamptz ELSE later END
WHERE id = ANY(@ids::uuid[]);

-- The reads of many tasks at once, so that a list asks no more queries
-- for holding more of them.

-- name: GetTasks :many
SELECT id, version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside, made_in FROM tasks
WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: ListMadeIn :many
-- The tasks made in a page, the oldest first, from after the place given.
SELECT id FROM tasks
WHERE org_grn = @org_grn AND made_in = @made_in
    AND (sqlc.narg('after_at')::timestamptz IS NULL
        OR (made_at, id) > (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY made_at, id
LIMIT @most;

-- name: TasksPeople :many
-- TaskPeople of each of the tasks given.
SELECT p.task_id, p.who_grn, p.reader, coalesce(b.owner_grn, '')::text AS owner_grn
FROM task_people p
LEFT JOIN registered_bots b ON b.grn = p.who_grn AND b.org_grn = p.org_grn AND b.state = 'active'
WHERE p.org_grn = @org_grn AND p.task_id = ANY(@ids::uuid[])
ORDER BY p.task_id, p.who_grn;

-- name: LastMoves :many
-- The latest move of each of the tasks given.
SELECT DISTINCT ON (task_id) task_id, id, by_grn, at, said, key_version FROM task_moves
WHERE org_grn = @org_grn AND task_id = ANY(@ids::uuid[])
ORDER BY task_id, seq DESC;

-- name: ListQuestions :many
-- Every question of each of the tasks given, the first first.
SELECT q.task_id, q.id, q.by_grn, q.at, q.withdrawn_at, q.said, q.key_version,
    a.by_grn AS answer_by, a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version,
    coalesce(q.outside, true)::boolean AS outside, coalesce(a.outside, true)::boolean AS answer_outside
FROM task_questions q
LEFT JOIN task_answers a ON a.org_grn = q.org_grn AND a.task_id = q.task_id AND a.question_id = q.id
WHERE q.org_grn = @org_grn AND q.task_id = ANY(@ids::uuid[])
ORDER BY q.task_id, q.seq;

-- name: ListLinks :many
SELECT task_id, service, target, locator FROM task_links
WHERE org_grn = @org_grn AND task_id = ANY(@ids::uuid[]) ORDER BY task_id, seq;

-- name: CountComments :many
SELECT task_id, count(*) AS comments FROM task_comments
WHERE org_grn = @org_grn AND task_id = ANY(@ids::uuid[])
GROUP BY task_id;

-- name: GetMoves :many
-- The moves of ids among those of the tasks.
SELECT task_id, id, by_grn, at, said, key_version FROM task_moves
WHERE org_grn = @org_grn AND task_id = ANY(@tasks::uuid[]) AND id = ANY(@ids::uuid[]);

-- name: GetComments :many
SELECT task_id, id, by_grn, at, edited_at, said, key_version, seq, coalesce(outside, true)::boolean AS outside FROM task_comments
WHERE org_grn = @org_grn AND task_id = ANY(@tasks::uuid[]) AND id = ANY(@ids::uuid[]);

-- name: InboxOrgs :many
-- The organizations of one's own rows among ids.
SELECT DISTINCT org_grn::text AS org_grn FROM inbox_rows
WHERE owner_grn = @who AND (kind <> 'mail' OR of_type = 'direct') AND of_type <> 'email_send' AND id = ANY(@ids::uuid[]) AND org_grn IS NOT NULL;

-- The rows that are of a link and of no task: what a service told
-- (garam-server ADR-0467 decision 13), and what was done with the
-- organization's data (ADR-0479 decision 8), which is asked for by
-- company. An event of no organization has no org_grn. A link is
-- ordered, among the links of one instant, by the ID its last 36
-- characters are, and a conversation's, which ends in no ID, by the MD5
-- of the link (task.InboxGroup.Key). What administrators are told of the organization's
-- email is read as a matter of its data (garam ADR-0482 decision 3).

-- name: ListInboxLinks :many
SELECT link, max(at)::timestamptz AS last_at FROM inbox_rows
WHERE owner_grn = @who AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND (of_type IN ('event', 'direct') OR @company::boolean AND of_type IN ('company', 'email_stop', 'email_domain'))
    AND gone_at IS NULL AND (done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR read_at IS NULL)
GROUP BY link
HAVING sqlc.narg('after_at')::timestamptz IS NULL OR max(at) < sqlc.narg('after_at')::timestamptz
    OR (max(at) = sqlc.narg('after_at')::timestamptz AND CASE WHEN link LIKE 'grn:%/iam/direct-message/%' THEN md5(link)::uuid::text ELSE right(link, 36) END > sqlc.narg('after_id')::text)
ORDER BY max(at) DESC,
    CASE WHEN link LIKE 'grn:%/iam/direct-message/%' THEN md5(link)::uuid::text ELSE right(link, 36) END
LIMIT @most;

-- name: ListInboxLinkLatest :many
-- The latest most rows of each of the links, the newest first. Who did
-- something with the organization's file is who asked for it: nobody
-- else downloads it, and garam alone fails one. Who ended a grant to
-- garam's staff is nobody where garam did.
SELECT l.id, l.link,
    (CASE WHEN l.of_type IN ('email_stop', 'email_domain') THEN 'company' ELSE l.of_type END)::text AS of_type,
    l.of_id, l.locator, l.event, l.event_kind,
    coalesce(CASE l.of_type WHEN 'email_stop' THEN 'email_stopped' WHEN 'email_domain' THEN l.notice
        ELSE l.company END, '')::text AS company,
    coalesce(e.asked_by, CASE WHEN l.company = 'staff_ended' THEN g.ended_by ELSE g.allowed_by END, '')::text AS company_by, l.at, l.read_at, l.done_at, l.later FROM (
    SELECT i.*, row_number() OVER (PARTITION BY i.link ORDER BY i.at DESC, i.id) AS nth
    FROM inbox_rows i
    WHERE i.owner_grn = @who AND i.org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
        AND (i.of_type IN ('event', 'direct') OR @company::boolean AND i.of_type IN ('company', 'email_stop', 'email_domain'))
        AND i.gone_at IS NULL AND i.link = ANY(@links::text[])
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
) l
LEFT JOIN org_exports e ON e.id = l.of_id AND e.org_grn = l.org_grn AND l.company IN ('export_asked', 'export_downloaded')
LEFT JOIN staff_grants g ON g.id = l.of_id AND g.org_grn = l.org_grn AND l.company IN ('staff_allowed', 'staff_changed', 'staff_ended')
WHERE l.nth <= @most::bigint
ORDER BY l.at DESC, l.id;

-- name: ListInboxOfLink :many
-- The rows of one link, the newest first, from after the place given.
SELECT i.id, i.link,
    (CASE WHEN i.of_type IN ('email_stop', 'email_domain') THEN 'company' ELSE i.of_type END)::text AS of_type,
    i.of_id, i.locator, i.event, i.event_kind,
    coalesce(CASE i.of_type WHEN 'email_stop' THEN 'email_stopped' WHEN 'email_domain' THEN i.notice
        ELSE i.company END, '')::text AS company,
    coalesce(e.asked_by, CASE WHEN i.company = 'staff_ended' THEN g.ended_by ELSE g.allowed_by END, '')::text AS company_by, i.at, i.read_at, i.done_at, i.later FROM inbox_rows i
LEFT JOIN org_exports e ON e.id = i.of_id AND e.org_grn = i.org_grn AND i.company IN ('export_asked', 'export_downloaded')
LEFT JOIN staff_grants g ON g.id = i.of_id AND g.org_grn = i.org_grn AND i.company IN ('staff_allowed', 'staff_changed', 'staff_ended')
WHERE i.owner_grn = @who AND i.org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND (i.of_type IN ('event', 'direct') OR @company::boolean AND i.of_type IN ('company', 'email_stop', 'email_domain'))
    AND i.gone_at IS NULL AND i.link = @link
    AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR i.at < sqlc.narg('after_at')::timestamptz
        OR (i.at = sqlc.narg('after_at')::timestamptz AND i.id > sqlc.narg('after_id')::uuid))
ORDER BY i.at DESC, i.id
LIMIT @most;

-- name: RunsOrg :one
-- Whether one is an owner or administrator of the organization who is
-- not suspended, whom alone the rows of its data are shown to.
SELECT EXISTS (SELECT 1 FROM org_members m
    WHERE m.org_grn = @org_grn::text AND m.user_grn = @who::text AND m.role IN ('owner', 'admin') AND m.suspended_at IS NULL);

-- name: ReaderIsOfOrg :one
SELECT EXISTS (SELECT 1 FROM cowork_parties p WHERE p.org_grn = @org_grn::text AND p.grn = @who::text AND p.active);

-- name: AddEventRow :exec
-- The row of one event: an event given twice is one row.
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, service, event, event_kind, locator, at)
VALUES (@who, NULLIF(@org_grn::text, ''), 'event', @link, 'event', @service, @event, @event_kind, @locator, @at)
ON CONFLICT (service, event) DO NOTHING;

-- name: TakeBackEventRows :exec
-- What `gone` takes back, of one reader or, where none is named, of each:
-- with a locator the rows of that place, without one the rows that said
-- the thing was shared, and with `*` every row of the link.
UPDATE inbox_rows SET gone_at = now()
WHERE (@who::text = '' OR owner_grn = @who) AND of_type = 'event' AND link = @link AND gone_at IS NULL
    AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND CASE @locator::text WHEN '*' THEN true WHEN '' THEN event_kind = 'shared' ELSE locator = @locator::text END;

-- name: ReplaceEventRows :exec
-- The rows a newer event of one place takes the place of, so that one
-- reader has one row of it.
UPDATE inbox_rows SET gone_at = now()
WHERE owner_grn = @who AND of_type = 'event' AND link = @link AND gone_at IS NULL
    AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND locator = @locator::text AND (service, event) IS DISTINCT FROM (@service::text, @event::bigint);

-- name: ReaderExists :one
SELECT EXISTS (SELECT 1 FROM users u WHERE u.grn = @who::text)
    OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = @who::text AND b.state = 'active') AS there;

-- name: SweepGoneRows :exec
DELETE FROM inbox_rows WHERE gone_at < now() - interval '30 days';

-- name: SweepOldRows :exec
-- A year after it came a row goes, but for a move's while its task has
-- a question nobody answered or took back. Which move sent it is sealed,
-- so every move's row of the task is kept.
DELETE FROM inbox_rows r
WHERE r.at < now() - interval '1 year' AND NOT (r.of_type = 'move' AND EXISTS (
    SELECT 1 FROM task_questions q
    WHERE q.org_grn = r.org_grn AND q.task_id = r.task_id AND q.withdrawn_at IS NULL
        AND NOT EXISTS (SELECT 1 FROM task_answers a
            WHERE a.org_grn = q.org_grn AND a.task_id = q.task_id AND a.question_id = q.id)));

-- name: HoldNoticeMove :one
-- Whether the notices of no organization have moved, held until the end
-- of the transaction: the move locks the row to be changed.
SELECT moved_at IS NOT NULL FROM notice_moving FOR SHARE;

-- name: HoldOrgNotices :exec
-- Held by who writes a notice of an organization until the end of its
-- transaction. The move takes the same lock whole before it copies the
-- last notices and marks the organization moved.
SELECT pg_advisory_xact_lock_shared(hashtextextended('garam:notices:' || @org_grn::text, 0));

-- name: LiveTaskErrands :many
SELECT * FROM task_errands
WHERE org_grn = @org_grn AND task_id = ANY(@ids::uuid[]) AND state <> 'over';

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
SELECT coalesce(display_name, name)::text AS name, look, switched_off_at FROM personal_bots
WHERE grn = @bot_grn AND owner_grn = @owner_grn
FOR SHARE;

-- name: OrgHasErrands :one
SELECT errands FROM orgs WHERE grn = @org_grn;

-- name: TaskErrandPressed :one
-- Whether the person's press was made before.
SELECT EXISTS (SELECT 1 FROM task_errands WHERE owner_grn = @owner_grn AND id = @id);

-- name: CountLiveTaskErrands :one
SELECT count(*) FROM task_errands WHERE owner_grn = @owner_grn AND state <> 'over';

-- name: InsertTaskErrand :exec
INSERT INTO task_errands (owner_grn, id, org_grn, task_id, bot_grn, bot_name, bot_look)
VALUES (@owner_grn, @id, @org_grn, @task_id, @bot_grn, @bot_name, sqlc.narg('bot_look'));

-- name: EndTaskErrand :exec
UPDATE task_errands SET state = 'over', since = now(), over_why = @why::text
WHERE org_grn = @org_grn AND task_id = @task_id AND state <> 'over';

-- name: OwnTaskErrand :one
-- One of the owner's errands, one that is over too, of an organization
-- whose tasks are moved.
SELECT e.* FROM task_errands e JOIN task_moving m ON m.org_grn = e.org_grn AND m.moved_at IS NOT NULL
WHERE e.owner_grn = @owner_grn AND e.id = @id;

-- name: HoldTaskErrand :one
SELECT * FROM task_errands WHERE owner_grn = @owner_grn AND id = @id FOR UPDATE;

-- name: HoldErrandSession :one
-- The session a run is taken in, held against its end.
SELECT id FROM sessions WHERE id = @id AND user_grn = @owner_grn FOR KEY SHARE;

-- name: ErrandBotPC :one
SELECT pc FROM personal_bots WHERE grn = @bot_grn AND owner_grn = @owner_grn;

-- name: LastTaskConversation :one
-- The conversation the task and the bot were last in; 0 where none was
-- begun.
SELECT coalesce(max(conversation), 0)::int FROM task_errands
WHERE org_grn = @org_grn AND task_id = @task_id AND bot_grn = @bot_grn;

-- name: TakeTaskErrand :one
UPDATE task_errands
SET state = 'working', since = now(), runs = runs + 1, session_id = @session_id::uuid, run_key = @run_key::text,
    heard_at = now(), conversation = @conversation::int, fresh = @fresh, stopped_why = NULL, start_over = false,
    clean_run = CASE WHEN @clean::boolean THEN runs + 1 END
WHERE owner_grn = @owner_grn AND id = @id
RETURNING *;

-- name: TaskConversationMarked :one
-- Whether any run of the conversation bears the mark of outside words.
SELECT EXISTS (
    SELECT 1 FROM task_errands
    WHERE org_grn = @org_grn AND task_id = @task_id AND bot_grn = @bot_grn AND conversation = @conversation::int
      AND clean_run IS DISTINCT FROM runs
);

-- name: MarkTaskErrand :exec
-- Outside words are in the errand's run from now on.
UPDATE task_errands SET clean_run = NULL WHERE owner_grn = @owner_grn AND id = @id;

-- name: MarkErrandOfMarkedTask :execrows
-- The same, where anything of the task that a run reads bears the mark
-- or is not known to be without it.
UPDATE task_errands e SET clean_run = NULL
WHERE e.owner_grn = @owner_grn AND e.id = @id AND e.clean_run IS NOT NULL AND EXISTS (
    SELECT 1 FROM tasks t WHERE t.org_grn = e.org_grn AND t.id = e.task_id AND t.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM task_comments c WHERE c.org_grn = e.org_grn AND c.task_id = e.task_id AND c.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM task_questions a WHERE a.org_grn = e.org_grn AND a.task_id = e.task_id AND a.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM task_answers a WHERE a.org_grn = e.org_grn AND a.task_id = e.task_id AND a.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM task_errand_questions a
    WHERE a.org_grn = e.org_grn AND a.task_id = e.task_id AND a.outside IS NOT FALSE
    UNION ALL
    SELECT 1 FROM task_errand_answers a
    WHERE a.org_grn = e.org_grn AND a.task_id = e.task_id AND a.outside IS NOT FALSE);

-- name: StopTaskErrand :execrows
UPDATE task_errands SET state = 'stopped', since = now(), stopped_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working' AND runs = @run AND session_id = @session_id::uuid
  AND heard_at > now() - make_interval(secs => @unheard_seconds::int);

-- name: StopWaitingTaskErrand :exec
-- An errand that waited too long, written as the clock has it.
UPDATE task_errands SET state = 'stopped', since = @since, stopped_why = 'waited'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'waiting';

-- name: AwaitTaskErrand :exec
-- An errand that waits for its bot's PC, again.
UPDATE task_errands
SET state = 'waiting', since = now(), session_id = NULL, run_key = NULL, heard_at = NULL, stopped_why = NULL,
    start_over = @start_over
WHERE owner_grn = @owner_grn AND id = @id;

-- name: LiveTaskErrandsOfOwner :many
SELECT * FROM task_errands WHERE owner_grn = @owner_grn AND state <> 'over' ORDER BY made_at, id;

-- name: TaskErrandBots :many
-- Of the bots among ids, the name and look each was picked with last. A
-- row whose owner was erased names nothing.
SELECT DISTINCT ON (bot_grn) bot_grn, bot_name, bot_look FROM task_errands
WHERE bot_grn = ANY(@ids::text[]) AND org_grn = @org_grn AND bot_name <> ''
ORDER BY bot_grn, made_at DESC, id;

-- name: TaskErrandsOfPC :many
-- What waits for a bot of the PC, and what the session has in hand.
SELECT e.* FROM task_errands e
JOIN orgs o ON o.grn = e.org_grn AND o.errands
JOIN task_moving m ON m.org_grn = e.org_grn AND m.moved_at IS NOT NULL
WHERE e.owner_grn = @owner_grn
  AND (e.state = 'waiting' AND EXISTS (
        SELECT 1 FROM personal_bots b WHERE b.grn = e.bot_grn AND b.owner_grn = e.owner_grn AND b.pc = @pc::text)
    OR e.state = 'working' AND e.session_id = @session_id::uuid)
ORDER BY e.since, e.id;

-- name: TaskErrandWaits :one
-- Whether an errand waits for a bot the PC of the runner says it has.
SELECT EXISTS (
    SELECT 1 FROM task_errands e
    JOIN orgs o ON o.grn = e.org_grn AND o.errands
    JOIN task_moving m ON m.org_grn = e.org_grn AND m.moved_at IS NOT NULL
    JOIN presence_states p ON p.participant_grn = e.bot_grn AND p.runner = @runner
    WHERE e.owner_grn = @owner_grn AND e.state = 'waiting'
      AND e.since > now() - make_interval(secs => @wait_seconds::int));

-- name: TaskErrandOwnerIn :one
SELECT EXISTS (SELECT 1 FROM org_members WHERE org_grn = @org_grn AND user_grn = @owner_grn);

-- name: TaskDoneAt :one
SELECT done_at FROM tasks WHERE org_grn = @org_grn AND id = @id;

-- name: EndOwnTaskErrand :exec
UPDATE task_errands SET state = 'over', since = now(), over_why = @why::text
WHERE owner_grn = @owner_grn AND id = @id AND state <> 'over';

-- name: HearTaskErrand :one
-- A request in a run counts as a word of its key. It finds nothing
-- where the run is not the one at work.
UPDATE task_errands e SET heard_at = now()
FROM orgs o, task_moving m
WHERE e.owner_grn = @owner_grn AND e.id = @id AND e.bot_grn = @bot_grn AND e.state = 'working' AND e.runs = @run
  AND e.session_id = @session_id::uuid AND e.run_key = @run_key::text
  AND e.heard_at > now() - make_interval(secs => @unheard_seconds::int)
  AND o.grn = e.org_grn AND o.errands AND m.org_grn = e.org_grn AND m.moved_at IS NOT NULL
RETURNING e.*;

-- name: LapseTaskErrand :execrows
-- A run whose key was not heard in time, written as the clock has it.
UPDATE task_errands
SET state = 'stopped', since = heard_at + make_interval(secs => @unheard_seconds::int), stopped_why = 'unheard'
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working'
  AND heard_at <= now() - make_interval(secs => @unheard_seconds::int);

-- name: AskTaskErrand :one
-- A run that waits on its owner.
UPDATE task_errands SET state = 'asking', since = now()
WHERE owner_grn = @owner_grn AND id = @id AND state = 'working' AND runs = @run
RETURNING *;

-- name: InsertTaskErrandQuestion :exec
INSERT INTO task_errand_questions (id, org_grn, task_id, owner_grn, errand_id, conversation, said, key_version)
VALUES (@id, @org_grn, @task_id, @owner_grn, @errand_id, @conversation, @said, @key_version);

-- name: LastTaskErrandQuestions :many
-- The last question of each live errand of the tasks, with its answer.
SELECT q.id, q.task_id, q.at, q.said, q.key_version, q.conversation,
       a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM task_errands e
CROSS JOIN LATERAL (
    SELECT * FROM task_errand_questions l WHERE l.owner_grn = e.owner_grn AND l.errand_id = e.id ORDER BY l.seq DESC LIMIT 1
) q
LEFT JOIN task_errand_answers a ON a.question_id = q.id
WHERE e.org_grn = @org_grn AND e.task_id = ANY(@ids::uuid[]) AND e.state <> 'over';

-- name: GetTaskErrandQuestion :one
SELECT q.id, q.task_id, q.at, q.said, q.key_version, q.conversation,
       a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM task_errand_questions q
LEFT JOIN task_errand_answers a ON a.question_id = q.id
WHERE q.owner_grn = @owner_grn AND q.errand_id = @errand_id AND q.id = @id;

-- name: InsertTaskErrandAnswer :exec
INSERT INTO task_errand_answers (question_id, org_grn, task_id, said, key_version)
VALUES (@question_id, @org_grn, @task_id, @said, @key_version);

-- name: RecordTaskErrandLet :exec
-- The owner's press that let the errand have a page, for the audit. The
-- session is the owner's.
INSERT INTO task_errand_events (org_grn, owner_grn, errand_id, task_id, bot_grn, state, run, session_id, let_page, let_opens, let_readers)
SELECT e.org_grn, e.owner_grn, e.id, e.task_id, e.bot_grn, e.state, e.runs, @session_id::uuid, @let_page::uuid, @let_opens::boolean, @let_readers::text[]
FROM task_errands e WHERE e.owner_grn = @owner_grn AND e.id = @id;

-- name: HoldsMessageOrigin :one
-- Whether the message or the mail a task is made from is there for who
-- to read: a message of a chat they are in, a mail they sent, were sent
-- or delivered. id is null where the name is no UUID.
SELECT (
    @kind::text = 'chat' AND EXISTS (
        SELECT 1 FROM org_messages m WHERE m.org_grn = @org_grn AND m.id = sqlc.narg('id')::uuid AND (
            NOT m.to_group AND @who::text IN (m.sender_grn, m.recipient_grn)
         OR m.to_group AND EXISTS (SELECT 1 FROM group_members g WHERE g.group_grn = m.recipient_grn AND g.member_grn = @who)))
 OR @kind = 'mail' AND EXISTS (
        SELECT 1 FROM registered_bot_mail bm
        WHERE bm.id = @named::text AND grn_org(bm.bot_grn) = grn_id(@org_grn)
          AND @who IN (bm.bot_grn, bm.person_grn, bm.from_bot_grn))
 OR @kind = 'org-mail' AND EXISTS (
        SELECT 1 FROM org_mail k
        WHERE k.id = sqlc.narg('id')::uuid AND k.org_grn = @org_grn AND (k.sender_grn = @who
           OR EXISTS (SELECT 1 FROM org_mail_recipients r WHERE r.mail_id = k.id AND r.user_grn = @who)))
)::boolean AS held;

-- name: SignedTaskErrands :many
-- Who each of the errands ids of the organization's tasks is of.
SELECT id, owner_grn, bot_grn, bot_name, bot_look FROM task_errands
WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: HeadsOfBots :many
-- The open tasks a bot of bots is a party of, or those done since a time.
-- Whether it is the assignee is in the head.
SELECT t.id, t.moved_at, t.done_at, t.head, t.key_version FROM tasks t
WHERE t.org_grn = @org_grn
    AND CASE WHEN sqlc.narg('done_since')::timestamptz IS NULL THEN t.done_at IS NULL
        ELSE t.done_at >= sqlc.narg('done_since')::timestamptz END
    AND t.id IN (SELECT p.task_id FROM task_people p
        WHERE p.org_grn = @org_grn AND p.who_grn = ANY(@bots::text[]) AND p.party)
    AND (NOT @held::boolean OR t.id = ANY(@among::uuid[]));

-- name: ConfirmTask :exec
UPDATE tasks SET confirmed_by = @by_grn::text, confirmed_version = version
WHERE org_grn = @org_grn AND id = @id;

-- name: TaskConfirmed :one
-- Whether the person confirmed that version before.
SELECT EXISTS (
    SELECT 1 FROM tasks
    WHERE org_grn = @org_grn AND id = @id AND confirmed_by = @by_grn::text AND confirmed_version = @version::bigint
)::boolean;

-- The statements of the move from where tasks were kept before
-- (ADR-0467 decisions 17 and 18): they take the times there were, and
-- the mark of outside words with them.

-- The way back from the move, and what the operator reads of it
-- (ADR-0467 decisions 18 to 20). Statements of the whole database, run
-- with every `serve api` stopped.

-- name: WaitingRows :many
-- The rows of a bot's Inbox that no run was started for, those never
-- weighed first.
SELECT id, task_id, of_type, of_id, (done_at IS NOT NULL)::boolean AS put_away FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND kind = 'task' AND gone_at IS NULL
    AND NOT started AND (weigh_after IS NULL OR weigh_after <= now())
ORDER BY weigh_after NULLS FIRST, seq
LIMIT @most;

-- name: LockWaitingRows :many
SELECT id, task_id, of_type, of_id, (done_at IS NOT NULL)::boolean AS put_away FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND id = ANY(@ids::uuid[])
    AND gone_at IS NULL AND NOT started
ORDER BY id
FOR UPDATE;

-- name: InboxRowsByID :many
-- The rows of tasks in a bot's Inbox that ids names, whether or not they
-- still wait.
SELECT id, task_id, of_type, of_id, (done_at IS NOT NULL)::boolean AS put_away,
    started, (gone_at IS NOT NULL)::boolean AS gone
FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND kind = 'task' AND id = ANY(@ids::uuid[]);

-- name: CloseRows :exec
-- A row that starts nothing any more.
UPDATE inbox_rows SET started = true WHERE id = ANY(@ids::uuid[]);

-- name: DeferRows :exec
UPDATE inbox_rows SET weigh_after = now() + interval '1 minute', limit_until = NULL
WHERE id = ANY(@ids::uuid[]) AND NOT started;

-- name: NoteRowsLimit :exec
UPDATE inbox_rows SET limit_until = now() + @after::interval WHERE id = ANY(@ids::uuid[]) AND NOT started;

-- name: TaskConfirmation :one
SELECT coalesce(confirmed_by, '')::text AS confirmed_by, coalesce(confirmed_version, 0)::bigint AS confirmed_version
FROM tasks WHERE org_grn = @org_grn AND id = @id;

-- name: TaskWriters :many
-- Who wrote the task, and in what work.
SELECT version, coalesce(by_grn, '')::text AS by_grn, asked_for, at, coalesce(depth + 1, 0)::integer AS depth
FROM task_changes
WHERE org_grn = @org_grn AND task_id = @task_id
ORDER BY version;

-- name: CommentWork :one
SELECT asked_for, coalesce(depth + 1, 0)::integer AS depth FROM task_comments
WHERE org_grn = @org_grn AND task_id = @task_id AND id = @id;

-- name: CountActiveAmong :one
-- How many of who are active in the organization.
SELECT count(DISTINCT p.grn) FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.grn = ANY(@who::text[]) AND p.active
  AND NOT EXISTS (SELECT 1 FROM bot_switch_offs o WHERE o.bot_grn = p.grn);

-- name: RunAskedRows :many
-- The rows of the task that started the run, or a run it follows: the one
-- it went on in place of, or whose calls it was begun for.
WITH RECURSIVE asked AS (
    SELECT @run_id::uuid AS id
    UNION
    SELECT p.id FROM asked a
    CROSS JOIN LATERAL (
        SELECT r.after_id AS id FROM bot_runs r WHERE r.id = a.id
        UNION ALL
        SELECT c.run_id FROM bot_run_rows w
        JOIN inbox_rows i ON i.id = w.row_id AND i.of_type = 'call'
        JOIN connection_calls c ON c.id = i.of_id
        WHERE w.run_id = a.id
    ) p
    WHERE p.id IS NOT NULL
)
SELECT DISTINCT i.id, i.task_id, i.of_type, i.of_id
FROM asked a
JOIN bot_run_rows w ON w.run_id = a.id
JOIN inbox_rows i ON i.id = w.row_id
WHERE i.kind = 'task' AND i.task_id = @task_id::uuid;

-- name: CloseTaskRows :exec
-- The rows of the task that wait for a bot among whom start nothing any
-- more: giving a task on starts no helper (garam ADR-0521). A row of a
-- person is not read for a start, so it stays as it is.
UPDATE inbox_rows SET started = true
WHERE org_grn = @org_grn::text AND task_id = @task_id::uuid AND owner_grn = ANY(@whom::text[])
    AND kind = 'task' AND NOT started;
