-- Tasks: what happened to each, what was asked with it, whom each names
-- and who put it off (garam ADR-0377, ADR-0381). What a move, a question
-- and an answer say is sealed in their column said.

-- name: InsertTaskMove :exec
INSERT INTO cowork_task_moves (id, node_id, by_grn, said, key_version, errand_id)
VALUES (@id, @node_id, @by_grn, @said, @key_version, sqlc.narg('errand_id'));

-- name: LastTaskMoves :many
-- The latest move of each of the pages ids.
SELECT DISTINCT ON (m.node_id) m.id, m.node_id, m.by_grn, m.at, m.said, m.key_version,
       coalesce(e.bot_name, '')::text AS bot_name, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn
FROM cowork_task_moves m LEFT JOIN cowork_errands e ON e.bot_grn = m.by_grn AND e.id = m.errand_id
WHERE m.node_id = ANY(@ids::uuid[])
ORDER BY m.node_id, m.seq DESC;

-- name: ListTaskMoves :many
-- What happened to the task of a page, the latest first, after the move
-- named, all of it for the zero UUID.
SELECT m.id, m.node_id, m.by_grn, m.at, m.said, m.key_version,
       coalesce(e.bot_name, '')::text AS bot_name, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn
FROM cowork_task_moves m LEFT JOIN cowork_errands e ON e.bot_grn = m.by_grn AND e.id = m.errand_id
WHERE m.node_id = @node_id
  AND (@after_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid
       OR m.seq < (SELECT a.seq FROM cowork_task_moves a WHERE a.id = @after_id AND a.node_id = @node_id))
ORDER BY m.seq DESC
LIMIT @max;

-- name: InsertQuestion :exec
INSERT INTO cowork_questions (id, node_id, by_grn, said, key_version)
VALUES (@id, @node_id, @by_grn, @said, @key_version);

-- name: ListQuestions :many
-- Every question asked on the pages ids, the first of each first, with
-- its answer where it has one.
SELECT q.id, q.node_id, q.by_grn, q.at, q.withdrawn_at, q.said, q.key_version,
       a.by_grn AS answer_by, a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM cowork_questions q LEFT JOIN cowork_answers a ON a.node_id = q.node_id AND a.question_id = q.id
WHERE q.node_id = ANY(@ids::uuid[])
ORDER BY q.node_id, q.seq;

-- name: WithdrawQuestions :exec
UPDATE cowork_questions SET withdrawn_at = now()
WHERE node_id = @node_id AND id = ANY(@ids::uuid[]) AND withdrawn_at IS NULL;

-- name: InsertAnswer :exec
INSERT INTO cowork_answers (node_id, question_id, by_grn, said, key_version)
VALUES (@node_id, @question_id, @by_grn, @said, @key_version);

-- name: PutTask :exec
-- Keeps a page in the index of tasks. It moved now where it is new to it
-- or moved is set, and was done when it first was since it last was not.
INSERT INTO cowork_tasks AS t (node_id, moved_at, done_at)
VALUES (@node_id, now(), CASE WHEN @done::boolean THEN now() END)
ON CONFLICT (node_id) DO UPDATE
SET moved_at = CASE WHEN @moved::boolean THEN now() ELSE t.moved_at END,
    done_at = CASE WHEN @done::boolean THEN coalesce(t.done_at, now()) END;

-- name: DropTaskPeople :exec
DELETE FROM cowork_task_people WHERE node_id = @node_id AND NOT (who_grn = ANY(@who::text[]));

-- name: PutTaskPeople :exec
INSERT INTO cowork_task_people (node_id, who_grn, moved_at)
SELECT t.node_id, w.who, t.moved_at FROM cowork_tasks t, unnest(@who::text[]) AS w(who) WHERE t.node_id = @node_id
ON CONFLICT (node_id, who_grn) DO UPDATE SET moved_at = EXCLUDED.moved_at;

-- name: DeleteTask :exec
DELETE FROM cowork_tasks WHERE node_id = @node_id;

-- name: EndTaskLaters :exec
-- A move brings the task back to everyone who put it off but whoever
-- made it.
DELETE FROM cowork_task_laters WHERE node_id = @node_id AND user_grn <> @by_grn;

-- name: PutTaskLater :exec
INSERT INTO cowork_task_laters (node_id, user_grn, until) VALUES (@node_id, @user_grn, @until)
ON CONFLICT (node_id, user_grn) DO UPDATE SET until = EXCLUDED.until;

-- name: DeleteTaskLater :exec
DELETE FROM cowork_task_laters WHERE node_id = @node_id AND user_grn = @user_grn;

-- name: TaskPages :many
-- The pages ids of the organization outside the trash.
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, n.body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, n.body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, true::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[]) AND n.trashed_at IS NULL;

-- name: TaskIndex :many
-- What the index keeps of the pages ids, and until when who put each
-- off, while that is to come.
SELECT t.node_id, t.moved_at, t.done_at, l.until
FROM cowork_tasks t LEFT JOIN cowork_task_laters l ON l.node_id = t.node_id AND l.user_grn = @who AND l.until > now()
WHERE t.node_id = ANY(@ids::uuid[]);

-- name: TaskIndexed :one
SELECT EXISTS (SELECT 1 FROM cowork_tasks WHERE node_id = @node_id);

-- name: UnreadTasks :many
-- Pages sealed before the index was kept that nobody has looked at
-- since, past one of them.
SELECT u.node_id, n.org_grn FROM cowork_tasks_unread u JOIN cowork_nodes n ON n.id = u.node_id
WHERE u.node_id > @after_id::uuid ORDER BY u.node_id LIMIT @max;

-- name: TaskRead :exec
DELETE FROM cowork_tasks_unread WHERE node_id = @node_id;

-- name: DateTask :exec
-- Dates a task that is new to the index by the last change of its page.
UPDATE cowork_tasks t SET moved_at = n.changed_at, done_at = CASE WHEN t.done_at IS NOT NULL THEN n.changed_at END
FROM cowork_nodes n WHERE t.node_id = @node_id AND n.id = t.node_id;

-- name: DateTaskPeople :exec
UPDATE cowork_task_people p SET moved_at = t.moved_at FROM cowork_tasks t WHERE p.node_id = @node_id AND t.node_id = p.node_id;

-- name: OpenTasksNaming :many
-- The tasks not done that name who, in every organization they are
-- active in or in one, the latest move first.
SELECT p.node_id, n.org_grn FROM cowork_task_people p
JOIN cowork_tasks t ON t.node_id = p.node_id AND t.done_at IS NULL
JOIN cowork_nodes n ON n.id = p.node_id AND n.trashed_at IS NULL
WHERE p.who_grn = @who AND (@org_grn::text = '' OR n.org_grn = @org_grn)
  AND EXISTS (SELECT 1 FROM cowork_parties a WHERE a.org_grn = n.org_grn AND a.grn = p.who_grn AND a.active)
ORDER BY p.moved_at DESC, p.node_id
LIMIT @max;

-- name: DoneTasksNaming :many
-- The done ones, the latest done first, after a time and page.
SELECT p.node_id, n.org_grn, t.done_at FROM cowork_task_people p
JOIN cowork_tasks t ON t.node_id = p.node_id AND t.done_at IS NOT NULL
JOIN cowork_nodes n ON n.id = p.node_id AND n.trashed_at IS NULL
WHERE p.who_grn = @who AND (@org_grn::text = '' OR n.org_grn = @org_grn)
  AND EXISTS (SELECT 1 FROM cowork_parties a WHERE a.org_grn = n.org_grn AND a.grn = p.who_grn AND a.active)
  AND (sqlc.narg('from_at')::timestamptz IS NULL OR t.done_at >= sqlc.narg('from_at'))
  AND (sqlc.narg('to_at')::timestamptz IS NULL OR t.done_at < sqlc.narg('to_at'))
  AND (sqlc.narg('before')::timestamptz IS NULL OR (t.done_at, p.node_id) < (sqlc.narg('before'), @before_id::uuid))
ORDER BY t.done_at DESC, p.node_id DESC
LIMIT @max;

-- name: CoworkNames :many
SELECT w.id::text AS id, cowork_name(w.id)::text AS name FROM unnest(@ids::text[]) AS w(id);

-- name: CoworkParty :one
-- Who the principal is in the organization, active alone.
SELECT p.grn, coalesce(p.owner_grn, '')::text AS owner_grn, p.bot FROM cowork_parties p
WHERE p.org_grn = @org_grn AND p.grn = @who AND p.active
LIMIT 1;

-- name: SeatParty :one
-- The bot in a seat a page may name, and its owner, '' for each while
-- the seat is empty. One that is a member's application still is none.
SELECT s.grn, coalesce(b.grn, '')::text AS bot_grn, coalesce(b.owner_grn, '')::text AS owner_grn
FROM bot_seats s LEFT JOIN registered_bots b ON b.grn = s.bot_grn
WHERE s.org_grn = @org_grn AND s.grn = @who AND NOT s.provisional;

-- name: OpenTasksPlaced :many
-- The pages of the open tasks that name one of who, the latest move
-- first, and nothing that is sealed.
SELECT n.id, t.moved_at FROM cowork_nodes n
JOIN cowork_tasks t ON t.node_id = n.id AND t.done_at IS NULL
WHERE n.org_grn = @org_grn AND n.trashed_at IS NULL
  AND EXISTS (SELECT 1 FROM cowork_task_people p WHERE p.node_id = n.id AND p.who_grn = ANY(@who::text[]))
ORDER BY t.moved_at DESC, n.id;

-- name: OpenTasksOf :many
-- The pages of the open tasks that name one of who, after a page, with
-- the values that say whom each is given to and nothing else of it.
SELECT n.id, n.key_version, n.properties, n.properties_sealed FROM cowork_nodes n
JOIN cowork_tasks t ON t.node_id = n.id AND t.done_at IS NULL
WHERE n.org_grn = @org_grn AND n.trashed_at IS NULL AND n.id > @after::uuid
  AND EXISTS (SELECT 1 FROM cowork_task_people p WHERE p.node_id = n.id AND p.who_grn = ANY(@who::text[]))
ORDER BY n.id
LIMIT @max;

-- name: NodeAuthors :many
SELECT id, author_grn FROM cowork_nodes WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: PutPageOnlyShare :exec
-- Shares the page alone, for the task on it. The role held before stands
-- where it lets them do as much.
INSERT INTO cowork_shares AS s (node_id, recipient_grn, role, shared_by, page_only) VALUES (@node_id, @recipient_grn, @role, @shared_by, true)
ON CONFLICT (node_id, recipient_grn, page_only)
DO UPDATE SET role = CASE WHEN s.role = 'edit' OR EXCLUDED.role = 'view' THEN s.role ELSE EXCLUDED.role END;

-- name: HoldsOrigin :one
-- Whether what a task is made from is there for who to read: a message
-- of a chat they are in, a mail they sent, were sent or delivered, a
-- message of the room page or a comment on the page. id is null where
-- the name is no UUID.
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
 OR @kind = 'room' AND EXISTS (
        SELECT 1 FROM cowork_room_messages rm WHERE rm.room_id = sqlc.narg('page')::uuid AND rm.id = sqlc.narg('id')::uuid)
 OR @kind = 'comment' AND EXISTS (
        SELECT 1 FROM cowork_comments c WHERE c.node_id = sqlc.narg('page')::uuid AND c.id = sqlc.narg('id')::uuid AND NOT c.deleted)
)::boolean AS held;

-- The statements that read an organization's tasks to move them to the
-- base (garam-server ADR-0467 decision 17).

-- name: MovingTasks :many
-- The pages of the organization that are tasks, past one of them.
SELECT t.node_id, t.moved_at, t.done_at, n.trashed_at, n.outside
FROM cowork_tasks t JOIN cowork_nodes n ON n.id = t.node_id
WHERE n.org_grn = @org_grn AND t.node_id > @after_id::uuid
ORDER BY t.node_id LIMIT @max;

-- name: ListSubtree :many
-- A page and every page under it, those in the trash too.
WITH RECURSIVE under AS (
    SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @id::uuid
    UNION
    SELECT c.id FROM cowork_nodes c JOIN under u ON c.parent_id = u.id
    WHERE c.org_grn = @org_grn
)
SELECT id FROM under;

-- name: MovingTask :many
-- The page as MovingTasks reads it, where it is a task.
SELECT t.node_id, t.moved_at, t.done_at, n.trashed_at, n.outside
FROM cowork_tasks t JOIN cowork_nodes n ON n.id = t.node_id
WHERE n.org_grn = @org_grn AND t.node_id = @node_id;

-- name: UnreadTasksOfOrg :many
SELECT u.node_id FROM cowork_tasks_unread u JOIN cowork_nodes n ON n.id = u.node_id
WHERE n.org_grn = @org_grn ORDER BY u.node_id;

-- name: MovingNotices :many
-- The notices of a task itself, which become rows of the Inbox of the
-- moves they are of. Those of a comment or a mention become events.
SELECT coalesce(user_grn, bot_grn)::text AS who_grn, by_grn, at, read_at FROM cowork_notices
WHERE node_id = @node_id AND comment_id IS NULL AND kind IN ('assigned', 'review', 'done')
ORDER BY at, id;

-- name: MovingLaters :many
SELECT user_grn, until FROM cowork_task_laters WHERE node_id = @node_id;

-- name: TaskUnder :one
-- Whether the page or one under it is a task.
WITH RECURSIVE sub AS (
    SELECT r.id FROM cowork_nodes r WHERE r.org_grn = @org_grn AND r.id = @id
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
SELECT EXISTS (SELECT 1 FROM sub JOIN cowork_tasks t ON t.node_id = sub.id)::boolean;

-- name: MovingErrands :many
SELECT * FROM cowork_errands WHERE org_grn = @org_grn AND node_id = @node_id ORDER BY made_at, id;

-- name: MovingErrandEvents :many
SELECT * FROM cowork_errand_events WHERE org_grn = @org_grn AND node_id = @node_id ORDER BY id;

-- name: MovingErrandQuestions :many
-- What the owners of a task's errands were asked, with the answers.
SELECT q.id, q.node_id, q.owner_grn, q.errand_id, q.conversation, q.at, q.said, q.key_version,
       a.at AS answer_at, a.said AS answer_said, a.key_version AS answer_key_version
FROM cowork_errand_questions q
LEFT JOIN cowork_errand_answers a ON a.node_id = q.node_id AND a.question_id = q.id
WHERE q.node_id = @node_id
ORDER BY q.seq;

-- name: MovingOrgNotices :many
-- The notices of a mention or a reply on the pages of the organization,
-- each under a number of the events, so that no later event is given it.
SELECT nextval(pg_get_serial_sequence('cowork_events', 'number'))::bigint AS number,
    coalesce(n.user_grn, n.bot_grn)::text AS who_grn, n.kind, n.node_id::uuid AS on_id, n.comment_id, n.at, n.read_at
FROM cowork_notices n JOIN cowork_nodes p ON p.id = n.node_id
WHERE p.org_grn = @org_grn AND n.kind IN ('mentioned', 'replied');

-- name: MovingOwnNotices :many
-- The same of the copies of personal pages, which are of no organization.
SELECT nextval(pg_get_serial_sequence('cowork_events', 'number'))::bigint AS number,
    coalesce(user_grn, bot_grn)::text AS who_grn, kind, copy_id::uuid AS on_id, comment_id, at, read_at
FROM cowork_notices
WHERE copy_id IS NOT NULL AND kind IN ('mentioned', 'replied');

-- name: NoteTaskPageChange :exec
INSERT INTO cowork_task_page_changes (org_grn, page_id) VALUES (@org_grn, @page_id) ON CONFLICT DO NOTHING;

-- name: CountTaskPageChanges :one
SELECT count(*) FROM cowork_task_page_changes;

-- name: ForgetTaskPageChanges :exec
DELETE FROM cowork_task_page_changes;

-- name: OldTaskRows :one
-- Whether the organization holds any row of before that the move would
-- take: of a task, of one in the trash too, a notice, a question or an
-- errand.
SELECT (EXISTS (SELECT 1 FROM cowork_tasks t JOIN cowork_nodes n ON n.id = t.node_id WHERE n.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM cowork_task_people p JOIN cowork_nodes n ON n.id = p.node_id WHERE n.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM cowork_task_moves m JOIN cowork_nodes n ON n.id = m.node_id WHERE n.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM cowork_notices k JOIN cowork_nodes n ON n.id = k.node_id WHERE n.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM cowork_questions q JOIN cowork_nodes n ON n.id = q.node_id WHERE n.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM cowork_errands e WHERE e.org_grn = @org_grn::text))::boolean AS old;

-- name: OwnNoticesLeft :one
-- Whether there is a notice of no organization.
SELECT EXISTS (SELECT 1 FROM cowork_notices WHERE node_id IS NULL);
