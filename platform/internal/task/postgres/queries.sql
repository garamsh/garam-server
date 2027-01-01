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
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside FROM tasks
WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: ShareTask :one
-- Holds a task as it is while it is read.
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside FROM tasks
WHERE org_grn = @org_grn AND id = @id FOR SHARE;

-- name: InsertTask :exec
INSERT INTO tasks (org_grn, id, head, text, key_version) VALUES (@org_grn, @id, @head, @text, @key_version);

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

-- name: HoldTaskWrites :exec
-- Holds the start of a move off until the transaction of a write ends.
SELECT pg_advisory_xact_lock_shared(hashtextextended('tasks moving ' || @org_grn::text, 0));

-- name: ShutTaskWrites :exec
-- Waits for the writes that read that there is no move.
SELECT pg_advisory_xact_lock(hashtextextended('tasks moving ' || @org_grn::text, 0));

-- name: GetTask :one
-- One task of a list, which is read at one instant and holds no lock.
SELECT version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside FROM tasks
WHERE org_grn = @org_grn AND id = @id;

-- name: ListOpenHeads :many
-- The open tasks that name who, or with reader those who was added to
-- read and is no party of.
SELECT t.id, t.moved_at, t.head, t.key_version FROM task_people p
JOIN tasks t ON t.org_grn = p.org_grn AND t.id = p.task_id
WHERE p.who_grn = @who AND p.org_grn = @org_grn AND t.done_at IS NULL
    AND CASE WHEN @reader::boolean THEN p.reader AND NOT p.party ELSE p.party END;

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
ORDER BY t.moved_at DESC, t.id
LIMIT @most;

-- name: ListInboxTasks :many
-- The tasks one has rows of, that of the newest row first, from after
-- the place given.
SELECT task_id, max(at)::timestamptz AS last_at FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id IS NOT NULL
    AND (done_at IS NOT NULL) = @done::boolean
    AND (NOT @unread::boolean OR read_at IS NULL)
GROUP BY task_id
HAVING sqlc.narg('after_at')::timestamptz IS NULL OR max(at) < sqlc.narg('after_at')::timestamptz
    OR (max(at) = sqlc.narg('after_at')::timestamptz AND task_id > sqlc.narg('after_id')::uuid)
ORDER BY max(at) DESC, task_id
LIMIT @most;

-- name: ListInboxLatest :many
-- The latest most rows of each of the tasks, the newest first.
SELECT id, task_id, of_type, of_id, at, read_at, done_at, later FROM (
    SELECT i.id, i.task_id, i.of_type, i.of_id, i.at, i.read_at, i.done_at, i.later,
        row_number() OVER (PARTITION BY i.task_id ORDER BY i.at DESC, i.id) AS nth
    FROM inbox_rows i
    WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.task_id = ANY(@tasks::uuid[])
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
) latest
WHERE nth <= @most::bigint
ORDER BY at DESC, id;

-- name: ListInboxOfTask :many
-- The rows of one task, the newest first, from after the place given.
SELECT id, task_id, of_type, of_id, at, read_at, done_at, later FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id = @task_id
    AND (done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR read_at IS NULL)
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR at < sqlc.narg('after_at')::timestamptz
        OR (at = sqlc.narg('after_at')::timestamptz AND id > sqlc.narg('after_id')::uuid))
ORDER BY at DESC, id
LIMIT @most;

-- name: ListInboxWaiting :many
-- The rows of moves that may wait for their reader: of an open task,
-- neither put away nor put off.
SELECT i.id, i.task_id, i.of_type, i.of_id, i.at, i.read_at, i.done_at, i.later FROM inbox_rows i
JOIN tasks t ON t.org_grn = i.org_grn AND t.id = i.task_id
WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.of_type = 'move' AND i.done_at IS NULL
    AND (i.later IS NULL OR i.later <= now()) AND t.done_at IS NULL
ORDER BY i.task_id;

-- name: ListInboxPutOff :many
-- The tasks with a row put off whose time has not come.
SELECT DISTINCT task_id FROM inbox_rows
WHERE owner_grn = @who AND org_grn = @org_grn::text AND task_id IS NOT NULL AND done_at IS NULL
    AND later > now();

-- name: CountInboxUnread :one
SELECT count(*) FROM inbox_rows
WHERE owner_grn = @who AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '') AND gone_at IS NULL AND kind <> 'mail' AND read_at IS NULL AND done_at IS NULL
    AND (@company::boolean OR kind <> 'company') AND (later IS NULL OR later <= now());

-- name: ActiveParties :many
SELECT grn FROM cowork_parties WHERE org_grn = @org_grn AND grn = ANY(@whom::text[]) AND active;

-- name: LockInboxRows :many
-- The rows of one's own among ids, of the organization where one is
-- named.
SELECT id, coalesce(org_grn, '')::text AS org_grn, task_id, of_type, of_id FROM inbox_rows
WHERE owner_grn = @who AND kind <> 'mail' AND id = ANY(@ids::uuid[]) AND gone_at IS NULL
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
SELECT id, version, made_at, moved_at, done_at, head, text, key_version, coalesce(outside, true)::boolean AS outside FROM tasks
WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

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
WHERE owner_grn = @who AND kind <> 'mail' AND id = ANY(@ids::uuid[]) AND org_grn IS NOT NULL;

-- The rows that are of a link and of no task: what a service told
-- (garam-server ADR-0467 decision 13), and what was done with the
-- organization's data (ADR-0479 decision 8), which is asked for by
-- company. An event of no organization has no org_grn. A link is
-- ordered, among the links of one instant, by the ID its last 36
-- characters are.

-- name: ListInboxLinks :many
SELECT link, max(at)::timestamptz AS last_at FROM inbox_rows
WHERE owner_grn = @who AND org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND (of_type = 'event' OR @company::boolean AND of_type = 'company')
    AND gone_at IS NULL AND (done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR read_at IS NULL)
GROUP BY link
HAVING sqlc.narg('after_at')::timestamptz IS NULL OR max(at) < sqlc.narg('after_at')::timestamptz
    OR (max(at) = sqlc.narg('after_at')::timestamptz AND right(link, 36) > sqlc.narg('after_id')::text)
ORDER BY max(at) DESC, right(link, 36)
LIMIT @most;

-- name: ListInboxLinkLatest :many
-- The latest most rows of each of the links, the newest first. Who did
-- something with the organization's file is who asked for it: nobody
-- else downloads it, and garam alone fails one.
SELECT l.id, l.link, l.of_type, l.of_id, l.locator, l.event, l.event_kind, l.company,
    coalesce(e.asked_by, '')::text AS company_by, l.at, l.read_at, l.done_at, l.later FROM (
    SELECT i.*, row_number() OVER (PARTITION BY i.link ORDER BY i.at DESC, i.id) AS nth
    FROM inbox_rows i
    WHERE i.owner_grn = @who AND i.org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
        AND (i.of_type = 'event' OR @company::boolean AND i.of_type = 'company')
        AND i.gone_at IS NULL AND i.link = ANY(@links::text[])
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
) l
LEFT JOIN org_exports e ON e.id = l.of_id AND e.org_grn = l.org_grn AND l.company IN ('export_asked', 'export_downloaded')
WHERE l.nth <= @most::bigint
ORDER BY l.at DESC, l.id;

-- name: ListInboxOfLink :many
-- The rows of one link, the newest first, from after the place given.
SELECT i.id, i.link, i.of_type, i.of_id, i.locator, i.event, i.event_kind, i.company,
    coalesce(e.asked_by, '')::text AS company_by, i.at, i.read_at, i.done_at, i.later FROM inbox_rows i
LEFT JOIN org_exports e ON e.id = i.of_id AND e.org_grn = i.org_grn AND i.company IN ('export_asked', 'export_downloaded')
WHERE i.owner_grn = @who AND i.org_grn IS NOT DISTINCT FROM NULLIF(@org_grn::text, '')
    AND (i.of_type = 'event' OR @company::boolean AND i.of_type = 'company')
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
        WHERE p.org_grn = @org_grn AND p.who_grn = ANY(@bots::text[]) AND p.party);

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

-- name: StartTasksMove :exec
INSERT INTO task_moving (org_grn) VALUES (@org_grn) ON CONFLICT (org_grn) DO NOTHING;

-- name: EndTasksMove :exec
UPDATE task_moving SET moved_at = now() WHERE org_grn = @org_grn AND moved_at IS NULL;

-- name: KeepMarks :exec
-- Rows are written with the mark they are given, not the writer's.
SELECT set_config('garam.writer', 'kept', true);

-- name: TakeInTask :execrows
INSERT INTO tasks (org_grn, id, made_at, moved_at, done_at, head, text, key_version, outside)
VALUES (@org_grn, @id, @made_at, @moved_at, sqlc.narg('done_at'), @head, @text, @key_version, sqlc.narg('outside'))
ON CONFLICT (org_grn, id) DO NOTHING;

-- name: TakeInMade :exec
INSERT INTO task_changes (org_grn, task_id, version, via, parts, at)
VALUES (@org_grn, @task_id, 1, 'garam', ARRAY['made'], @at);

-- name: HoldTask :exec
INSERT INTO task_held (org_grn, task_id) VALUES (@org_grn, @task_id);

-- name: TakeInMove :exec
INSERT INTO task_moves (org_grn, task_id, id, by_grn, errand_id, at, said, key_version)
VALUES (@org_grn, @task_id, @id, sqlc.narg('by_grn'), sqlc.narg('errand_id'), @at, @said, @key_version);

-- name: TakeInQuestion :exec
INSERT INTO task_questions (org_grn, task_id, id, by_grn, at, withdrawn_at, said, key_version, outside)
VALUES (@org_grn, @task_id, @id, @by_grn, @at, sqlc.narg('withdrawn_at'), @said, @key_version, sqlc.narg('outside'));

-- name: TakeInAnswer :exec
INSERT INTO task_answers (org_grn, task_id, question_id, by_grn, at, said, key_version, outside)
VALUES (@org_grn, @task_id, @question_id, @by_grn, @at, @said, @key_version, sqlc.narg('outside'));

-- name: TakeInErrandQuestion :exec
INSERT INTO task_errand_questions (id, org_grn, task_id, owner_grn, errand_id, conversation, at, said, key_version)
VALUES (@id, @org_grn, @task_id, @owner_grn, @errand_id, @conversation, @at, @said, @key_version);

-- name: TakeInErrandAnswer :exec
INSERT INTO task_errand_answers (question_id, org_grn, task_id, at, said, key_version, outside)
VALUES (@question_id, @org_grn, @task_id, @at, @said, @key_version, sqlc.narg('outside'));

-- name: TakeInInboxRow :exec
-- As AddInboxRows, with the time it came and the marks it had.
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, task_id, of_type, of_id, at, read_at, later)
SELECT @owner_grn, @org_grn::text, 'task', @link, @task_id, 'move', @of_id, @at, sqlc.narg('read_at'), sqlc.narg('later')
WHERE EXISTS (SELECT 1 FROM cowork_parties p WHERE p.org_grn = @org_grn::text AND p.grn = @owner_grn AND p.active)
ON CONFLICT (owner_grn, org_grn, task_id, of_type, of_id) DO NOTHING;

-- name: NoteUnopened :exec
INSERT INTO task_move_unopened (org_grn, page_id) VALUES (@org_grn, @page_id) ON CONFLICT DO NOTHING;

-- name: TakeInErrand :exec
INSERT INTO task_errands (owner_grn, id, org_grn, task_id, bot_grn, bot_name, bot_look, state, since, runs, made_at,
    over_why, session_id, run_key, heard_at, conversation, fresh, stopped_why, start_over, gone_at, left_at)
VALUES (@owner_grn, @id, @org_grn, @task_id, @bot_grn, @bot_name, sqlc.narg('bot_look'), @state, @since, @runs, @made_at,
    sqlc.narg('over_why'), sqlc.narg('session_id'), sqlc.narg('run_key'), sqlc.narg('heard_at'),
    sqlc.narg('conversation'), @fresh, sqlc.narg('stopped_why'), @start_over, sqlc.narg('gone_at'), sqlc.narg('left_at'));

-- name: DropErrandEvents :exec
-- Takes back what the inserts of a move recorded, which the events there
-- were stand in place of.
DELETE FROM task_errand_events WHERE org_grn = @org_grn AND task_id = @task_id;

-- name: TakeInErrandEvent :exec
INSERT INTO task_errand_events (org_grn, owner_grn, errand_id, task_id, bot_grn, state, why, at, run, session_id,
    let_page, let_opens, let_readers)
VALUES (@org_grn, @owner_grn, @errand_id, @task_id, @bot_grn, @state, sqlc.narg('why'), @at, sqlc.narg('run'),
    sqlc.narg('session_id'), sqlc.narg('let_page'), sqlc.narg('let_opens'), sqlc.narg('let_readers'));

-- name: ShutOrgNotices :exec
-- Waits for who writes a notice of the organization, and holds off the
-- next until the end of the transaction.
SELECT pg_advisory_xact_lock(hashtextextended('garam:notices:' || @org_grn::text, 0));

-- name: ShutNoticeMove :one
-- As ShutOrgNotices for the notices of no organization.
SELECT moved_at IS NOT NULL FROM notice_moving FOR UPDATE;

-- name: EndNoticeMove :exec
UPDATE notice_moving SET moved_at = now();

-- name: TakeInEventRow :exec
-- As AddEventRow, with whether it was read.
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, service, event, event_kind, locator, at, read_at)
SELECT @who::text, NULLIF(@org_grn::text, ''), 'event', @link, 'event', @service::text, @event::bigint, @event_kind::text,
    @locator::text, @at, sqlc.narg('read_at')
WHERE EXISTS (SELECT 1 FROM users u WHERE u.grn = @who::text)
    OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = @who::text AND b.state = 'active')
ON CONFLICT (service, event) DO NOTHING;

-- name: UnmovedOrgs :many
SELECT o.grn FROM orgs o
WHERE NOT EXISTS (SELECT 1 FROM org_deletions d WHERE d.org_grn = o.grn AND d.erasing_at IS NOT NULL)
    AND NOT EXISTS (SELECT 1 FROM task_moving m WHERE m.org_grn = o.grn AND m.moved_at IS NOT NULL)
ORDER BY o.grn;

-- The way back from the move, and what the operator reads of it
-- (ADR-0467 decisions 18 to 20). Statements of the whole database, run
-- with every `serve api` stopped.

-- name: UnopenedPages :many
SELECT org_grn, page_id FROM task_move_unopened ORDER BY org_grn, page_id;

-- name: LeaveUnopened :execrows
DELETE FROM task_move_unopened WHERE org_grn = @org_grn AND page_id = @page_id;

-- name: ShutMovedTasks :exec
LOCK TABLE task_moving, notice_moving IN EXCLUSIVE MODE;

-- name: CountChangedSinceMove :one
-- The tasks of moved organizations made, changed or deleted since.
WITH moved AS (SELECT org_grn, moved_at FROM task_moving WHERE moved_at IS NOT NULL)
SELECT count(*) FROM (
    SELECT t.org_grn, t.id FROM tasks t JOIN moved m USING (org_grn) WHERE t.made_at > m.moved_at
    UNION SELECT c.org_grn, c.task_id FROM task_changes c JOIN moved m USING (org_grn) WHERE c.at > m.moved_at
    UNION SELECT v.org_grn, v.task_id FROM task_moves v JOIN moved m USING (org_grn) WHERE v.at > m.moved_at
    UNION SELECT k.org_grn, k.task_id FROM task_comments k JOIN moved m USING (org_grn)
        WHERE k.at > m.moved_at OR k.edited_at > m.moved_at
    UNION SELECT e.org_grn, e.task_id FROM task_errands e JOIN moved m USING (org_grn) WHERE e.made_at > m.moved_at
    UNION SELECT q.org_grn, q.task_id FROM task_errand_questions q JOIN moved m USING (org_grn) WHERE q.at > m.moved_at
    UNION SELECT a.org_grn, a.task_id FROM task_errand_answers a JOIN moved m USING (org_grn) WHERE a.at > m.moved_at
    UNION SELECT g.org_grn, g.task_id FROM task_gone g JOIN moved m USING (org_grn)
    UNION SELECT g.org_grn, g.task_id FROM task_gone_comments g JOIN moved m USING (org_grn)
) AS changed;

-- name: DropMovedInboxRows :exec
-- Those of tasks and of what Cowork told. A call's and an export's rows
-- are not the move's.
DELETE FROM inbox_rows WHERE of_type IN ('move', 'comment', 'event');

-- name: DropMovedErrands :exec
DELETE FROM task_errands;

-- name: DropMovedErrandRecords :exec
DELETE FROM task_errand_events;

-- name: DropMovedTasks :exec
DELETE FROM tasks;

-- name: DropMovedGone :exec
DELETE FROM task_gone;

-- name: DropMovedUnopened :exec
DELETE FROM task_move_unopened;

-- name: UnmarkNotices :exec
UPDATE notice_moving SET moved_at = NULL;

-- name: UnmarkTasks :exec
DELETE FROM task_moving;

-- name: HeldTasks :many
SELECT task_id FROM task_held WHERE org_grn = @org_grn ORDER BY task_id;

-- name: HeldOrgs :many
SELECT DISTINCT org_grn FROM task_held ORDER BY org_grn;

-- name: DropHeldErrands :exec
-- Before their task is moved anew, with what was asked and said of them.
DELETE FROM task_errands e WHERE e.org_grn = @org_grn AND e.task_id = @task_id
  AND EXISTS (SELECT 1 FROM task_held h WHERE h.org_grn = e.org_grn AND h.task_id = e.task_id);

-- name: DropHeldErrandEvents :exec
DELETE FROM task_errand_events e WHERE e.org_grn = @org_grn AND e.task_id = @task_id
  AND EXISTS (SELECT 1 FROM task_held h WHERE h.org_grn = e.org_grn AND h.task_id = e.task_id);

-- name: DropHeld :execrows
-- Only a task still held.
DELETE FROM tasks t WHERE t.org_grn = @org_grn AND t.id = @task_id
  AND EXISTS (SELECT 1 FROM task_held h WHERE h.org_grn = t.org_grn AND h.task_id = t.id);

-- name: ForgetGone :exec
-- Nobody saw a held task, so nobody is told that it went.
DELETE FROM task_gone WHERE org_grn = @org_grn AND task_id = @task_id;

-- name: MoveChecked :one
-- Whether the move of org may go on without reading its rules: it is
-- begun, or an operator passed it.
SELECT (EXISTS (SELECT 1 FROM task_moving m WHERE m.org_grn = @org_grn)
    OR EXISTS (SELECT 1 FROM task_move_forbidden f WHERE f.org_grn = @org_grn AND f.passed_at IS NOT NULL))::boolean;

-- name: NoteForbidden :exec
INSERT INTO task_move_forbidden (org_grn, rules) VALUES (@org_grn, @rules)
ON CONFLICT (org_grn) DO UPDATE SET rules = excluded.rules;

-- name: ClearForbidden :exec
DELETE FROM task_move_forbidden WHERE org_grn = @org_grn AND passed_at IS NULL;

-- name: Forbidden :many
SELECT org_grn, rules FROM task_move_forbidden WHERE passed_at IS NULL ORDER BY org_grn;

-- name: PassForbidden :execrows
-- Only an organization held for its rules and not moved yet.
UPDATE task_move_forbidden f SET passed_at = now()
WHERE f.org_grn = @org_grn AND f.passed_at IS NULL;

-- name: ForgetForbidden :exec
DELETE FROM task_move_forbidden;

-- name: OldestOwner :one
SELECT user_grn FROM org_members
WHERE org_grn = @org_grn AND role = 'owner' AND suspended_at IS NULL
ORDER BY created_at, user_grn LIMIT 1;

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

-- name: CloseRows :exec
-- A row that starts nothing any more.
UPDATE inbox_rows SET started = true WHERE id = ANY(@ids::uuid[]);

-- name: DeferRows :exec
UPDATE inbox_rows SET weigh_after = now() + interval '1 minute' WHERE id = ANY(@ids::uuid[]) AND NOT started;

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
SELECT count(DISTINCT grn) FROM cowork_parties
WHERE org_grn = @org_grn AND grn = ANY(@who::text[]) AND active;
