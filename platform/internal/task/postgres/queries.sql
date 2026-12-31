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
INSERT INTO task_changes (org_grn, task_id, version, by_grn, via, parts)
SELECT t.org_grn, t.id, t.version, @by_grn, @via, @parts::text[] FROM tasks t WHERE t.org_grn = @org_grn AND t.id = @id;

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
INSERT INTO task_moves (org_grn, task_id, id, by_grn, said, key_version)
VALUES (@org_grn, @task_id, @id, @by_grn, @said, @key_version);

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

-- name: ListQuestions :many
SELECT q.id, q.by_grn, q.at, q.withdrawn_at, q.said, q.key_version,
    a.by_grn AS answer_by, a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version,
    coalesce(q.outside, true)::boolean AS outside, coalesce(a.outside, true)::boolean AS answer_outside
FROM task_questions q
LEFT JOIN task_answers a ON a.org_grn = q.org_grn AND a.task_id = q.task_id AND a.question_id = q.id
WHERE q.org_grn = @org_grn AND q.task_id = @task_id
ORDER BY q.seq;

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
  AND c.parts <@ ARRAY['title', 'text', 'due', 'links']::text[];

-- name: ListLinks :many
SELECT service, target, locator FROM task_links
WHERE org_grn = @org_grn AND task_id = @task_id ORDER BY seq;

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

-- name: CountComments :one
SELECT count(*) FROM task_comments WHERE org_grn = @org_grn AND task_id = @task_id;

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
INSERT INTO task_comments (org_grn, task_id, id, by_grn, said, key_version)
VALUES (@org_grn, @task_id, @id, @by_grn, @said, @key_version);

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

-- name: TasksMoved :one
SELECT moved_at IS NOT NULL FROM task_moving WHERE org_grn = @org_grn;
