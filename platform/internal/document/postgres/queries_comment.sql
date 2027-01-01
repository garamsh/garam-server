-- What is said about pages (garam ADR-0379, ADR-0383). page is a page's
-- identifier or a copy's: both are random, so one names no other.

-- name: LockComment :one
SELECT k.id, k.thread_id, k.seq, k.author_grn, coalesce(u.nickname, b.name, e.bot_name, '')::text AS name, k.errand_id,
       (b.grn IS NOT NULL OR e.id IS NOT NULL)::boolean AS bot, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn, coalesce(f.nickname, '')::text AS for_name,
       k.body, k.body_sealed, k.place AS place, k.key_version, coalesce(k.outside, true)::boolean AS outside, k.created_at, k.edited_at, k.deleted, k.resolved_by, k.resolved_at,
       coalesce(ru.nickname, rb.name, '')::text AS resolved_name
FROM cowork_comments k
LEFT JOIN users u ON u.grn = k.author_grn
LEFT JOIN registered_bots b ON b.grn = k.author_grn
LEFT JOIN cowork_errands e ON e.bot_grn = k.author_grn AND e.id = k.errand_id
LEFT JOIN users f ON f.grn = e.owner_grn
LEFT JOIN users ru ON ru.grn = k.resolved_by
LEFT JOIN registered_bots rb ON rb.grn = k.resolved_by
WHERE k.id = @id AND (k.node_id = @page::uuid OR k.copy_id = @page::uuid)
FOR UPDATE OF k;

-- name: LatestComments :many
-- The latest comments on a page, newest first, without their places.
SELECT k.id, k.thread_id, k.seq, k.author_grn, coalesce(u.nickname, b.name, e.bot_name, '')::text AS name, k.errand_id,
       (b.grn IS NOT NULL OR e.id IS NOT NULL)::boolean AS bot, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn, coalesce(f.nickname, '')::text AS for_name,
       k.body, k.body_sealed, NULL::bytea AS place, k.key_version, coalesce(k.outside, true)::boolean AS outside, k.created_at, k.edited_at, k.deleted, k.resolved_by, k.resolved_at,
       coalesce(ru.nickname, rb.name, '')::text AS resolved_name
FROM cowork_comments k
LEFT JOIN users u ON u.grn = k.author_grn
LEFT JOIN registered_bots b ON b.grn = k.author_grn
LEFT JOIN cowork_errands e ON e.bot_grn = k.author_grn AND e.id = k.errand_id
LEFT JOIN users f ON f.grn = e.owner_grn
LEFT JOIN users ru ON ru.grn = k.resolved_by
LEFT JOIN registered_bots rb ON rb.grn = k.resolved_by
WHERE k.node_id = @page::uuid OR k.copy_id = @page::uuid
ORDER BY k.seq DESC LIMIT @max;

-- name: ThreadComments :many
-- The comments of a conversation, newest first, without their places.
SELECT k.id, k.thread_id, k.seq, k.author_grn, coalesce(u.nickname, b.name, e.bot_name, '')::text AS name, k.errand_id,
       (b.grn IS NOT NULL OR e.id IS NOT NULL)::boolean AS bot, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn, coalesce(f.nickname, '')::text AS for_name,
       k.body, k.body_sealed, NULL::bytea AS place, k.key_version, coalesce(k.outside, true)::boolean AS outside, k.created_at, k.edited_at, k.deleted, k.resolved_by, k.resolved_at,
       coalesce(ru.nickname, rb.name, '')::text AS resolved_name
FROM cowork_comments k
LEFT JOIN users u ON u.grn = k.author_grn
LEFT JOIN registered_bots b ON b.grn = k.author_grn
LEFT JOIN cowork_errands e ON e.bot_grn = k.author_grn AND e.id = k.errand_id
LEFT JOIN users f ON f.grn = e.owner_grn
LEFT JOIN users ru ON ru.grn = k.resolved_by
LEFT JOIN registered_bots rb ON rb.grn = k.resolved_by
WHERE k.thread_id = @thread_id
ORDER BY k.seq DESC LIMIT @max;

-- name: PlacedComments :many
-- The first comment of every conversation on a page that is on words.
SELECT k.id, k.thread_id, k.seq, k.author_grn, coalesce(u.nickname, b.name, e.bot_name, '')::text AS name, k.errand_id,
       (b.grn IS NOT NULL OR e.id IS NOT NULL)::boolean AS bot, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn, coalesce(f.nickname, '')::text AS for_name,
       k.body, k.body_sealed, k.place AS place, k.key_version, coalesce(k.outside, true)::boolean AS outside, k.created_at, k.edited_at, k.deleted, k.resolved_by, k.resolved_at,
       coalesce(ru.nickname, rb.name, '')::text AS resolved_name
FROM cowork_comments k
LEFT JOIN users u ON u.grn = k.author_grn
LEFT JOIN registered_bots b ON b.grn = k.author_grn
LEFT JOIN cowork_errands e ON e.bot_grn = k.author_grn AND e.id = k.errand_id
LEFT JOIN users f ON f.grn = e.owner_grn
LEFT JOIN users ru ON ru.grn = k.resolved_by
LEFT JOIN registered_bots rb ON rb.grn = k.resolved_by
WHERE (k.node_id = @page::uuid OR k.copy_id = @page::uuid) AND k.place IS NOT NULL
ORDER BY k.seq;

-- name: ListThreads :many
-- The open or the resolved conversations of a page, the last said in
-- first, or the one named.
SELECT k.id, k.thread_id, k.seq, k.author_grn, coalesce(u.nickname, b.name, e.bot_name, '')::text AS name, k.errand_id,
       (b.grn IS NOT NULL OR e.id IS NOT NULL)::boolean AS bot, e.bot_look, coalesce(e.owner_grn, '')::text AS for_grn, coalesce(f.nickname, '')::text AS for_name,
       k.body, k.body_sealed, k.place AS place, k.key_version, coalesce(k.outside, true)::boolean AS outside, k.created_at, k.edited_at, k.deleted, k.resolved_by, k.resolved_at,
       coalesce(ru.nickname, rb.name, '')::text AS resolved_name,
       l.count, l.last_seq, l.last_at
FROM cowork_comments k
CROSS JOIN LATERAL (
    SELECT count(*)::integer AS count, max(r.seq)::bigint AS last_seq, max(r.created_at)::timestamptz AS last_at
    FROM cowork_comments r WHERE r.thread_id = k.id
) l
LEFT JOIN users u ON u.grn = k.author_grn
LEFT JOIN registered_bots b ON b.grn = k.author_grn
LEFT JOIN cowork_errands e ON e.bot_grn = k.author_grn AND e.id = k.errand_id
LEFT JOIN users f ON f.grn = e.owner_grn
LEFT JOIN users ru ON ru.grn = k.resolved_by
LEFT JOIN registered_bots rb ON rb.grn = k.resolved_by
WHERE k.thread_id = k.id AND (k.node_id = @page::uuid OR k.copy_id = @page::uuid)
  AND CASE WHEN sqlc.narg('thread')::uuid IS NOT NULL THEN k.id = sqlc.narg('thread')::uuid
           ELSE (k.resolved_at IS NOT NULL) = @resolved::boolean AND (@before::bigint = 0 OR l.last_seq < @before::bigint) END
ORDER BY l.last_seq DESC LIMIT @max;

-- name: ThreadAuthors :many
-- Who has a comment in a conversation, a deleted one aside.
SELECT DISTINCT author_grn FROM cowork_comments WHERE thread_id = @thread_id AND NOT deleted ORDER BY author_grn;

-- name: ThreadSize :one
SELECT count(*)::integer AS comments FROM cowork_comments WHERE thread_id = @thread_id;

-- name: InsertComment :one
INSERT INTO cowork_comments (id, node_id, copy_id, thread_id, author_grn, body, key_version, body_sealed, place, errand_id)
VALUES (@id, sqlc.narg('node_id'), sqlc.narg('copy_id'), @thread_id, @author_grn, '', @key_version, @body_sealed, @place, sqlc.narg('errand_id'))
RETURNING created_at, coalesce(outside, true)::boolean AS outside;

-- name: SetComment :one
-- Writes what a comment's row keeps sealed; edited is set where its
-- writer changed it, and deleted where nothing is left but its replies.
UPDATE cowork_comments
SET body = '', key_version = @key_version, body_sealed = @body_sealed, place = @place,
    edited_at = CASE WHEN @edited::boolean THEN now() ELSE edited_at END, deleted = deleted OR @deleted::boolean
WHERE id = @id
RETURNING edited_at, coalesce(outside, true)::boolean AS outside;

-- name: ResolveThread :one
-- Resolves a conversation, or reopens it where by is NULL.
UPDATE cowork_comments
SET resolved_by = sqlc.narg('by'), resolved_at = CASE WHEN sqlc.narg('by')::text IS NULL THEN NULL ELSE now() END
WHERE id = @id
RETURNING resolved_at;

-- name: DeleteComment :exec
DELETE FROM cowork_comments WHERE id = @id;

-- name: MoveNodeComments :exec
UPDATE cowork_nodes SET comments_revision = comments_revision + 1 WHERE id = @id;

-- name: MoveCopyComments :exec
UPDATE cowork_copies SET comments_revision = comments_revision + 1 WHERE id = @id;

-- name: CommentsStates :many
-- How many conversations are open on each page or copy, and the
-- revision of its comments.
SELECT p.id, p.comments_revision, (
    SELECT count(*) FROM cowork_comments k
    WHERE (k.node_id = p.id OR k.copy_id = p.id) AND k.thread_id = k.id AND k.resolved_at IS NULL
)::integer AS open
FROM (
    SELECT n.id, n.comments_revision FROM cowork_nodes n WHERE n.id = ANY(@pages::uuid[])
    UNION ALL
    SELECT c.id, c.comments_revision FROM cowork_copies c WHERE c.id = ANY(@pages::uuid[])
) p;

-- name: CopyReaders :many
-- Who reads a copy: its owner, and the recipients who share an
-- organization with them still.
SELECT c.owner_grn::text AS who FROM cowork_copies c WHERE c.id = @id
UNION
SELECT s.recipient_grn FROM cowork_shares s JOIN cowork_copies c ON c.id = s.copy_id
WHERE s.copy_id = @id AND cowork_shares_an_org(c.owner_grn, s.recipient_grn);
