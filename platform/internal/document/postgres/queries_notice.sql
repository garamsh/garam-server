-- What Cowork tells people and bots (garam ADR-0377 decision 17,
-- ADR-0379 decision 8).

-- name: PutCommentNotices :exec
-- Tells each of whom, people and bots, of a comment on a page or on a
-- copy, never its writer. Told of it before, one keeps that notice,
-- which is a new one, unread, where it only now mentions them.
INSERT INTO cowork_notices AS k (node_id, copy_id, comment_id, user_grn, bot_grn, by_grn, kind, errand_id)
SELECT sqlc.narg('node_id'), sqlc.narg('copy_id'), @comment_id::uuid,
       CASE WHEN grn_type(w.who) <> 'bot' THEN w.who END, CASE WHEN grn_type(w.who) = 'bot' THEN w.who END, @by_grn, @kind, sqlc.narg('errand_id')
FROM (SELECT DISTINCT who FROM unnest(@whom::text[]) AS t(who)) w
WHERE w.who <> @by_grn AND (grn_type(w.who) = 'bot' OR EXISTS (SELECT 1 FROM users u WHERE u.grn = w.who))
ON CONFLICT (comment_id, coalesce(user_grn, bot_grn)) WHERE comment_id IS NOT NULL
DO UPDATE SET kind = EXCLUDED.kind,
    id = CASE WHEN EXCLUDED.kind = 'mentioned' AND k.kind <> 'mentioned' THEN gen_random_uuid() ELSE k.id END,
    at = CASE WHEN EXCLUDED.kind = 'mentioned' AND k.kind <> 'mentioned' THEN now() ELSE k.at END,
    read_at = CASE WHEN EXCLUDED.kind = 'mentioned' AND k.kind <> 'mentioned' THEN NULL ELSE k.read_at END;

-- name: DeleteCommentNotices :exec
-- Takes back what a comment told whom, or everybody where all is set.
DELETE FROM cowork_notices
WHERE comment_id = @comment_id::uuid AND (@all_told::boolean OR coalesce(user_grn, bot_grn) = ANY(@whom::text[]));

-- name: ListNotices :many
-- What Cowork tells one person or bot, the latest first: of the pages
-- outside the trash of the organizations they are active in, of their
-- own copies and of the copies shared with them. A bot on an errand is
-- named and drawn as it was when it was picked: of an errand Cowork
-- holds no row of, a task's, errand_id says to ask the base.
SELECT k.id, k.kind, k.by_grn, coalesce(e.bot_name, cowork_name(k.by_grn))::text AS by_name, e.bot_look,
       (CASE WHEN e.id IS NULL THEN k.errand_id END)::uuid AS base_errand, k.at, (k.read_at IS NOT NULL)::boolean AS read,
       k.comment_id, m.thread_id, k.node_id, k.copy_id,
       coalesce(n.org_grn, '')::text AS org_grn, coalesce(o.name, '')::text AS org_name,
       coalesce(c.owner_grn, '')::text AS copy_owner, coalesce(c.source, '')::text AS copy_source, s.id AS share_id,
       coalesce(n.title, c.name, '')::text AS title, coalesce(n.title_sealed, c.name_sealed) AS title_sealed,
       coalesce(n.key_version, c.key_version, 0)::integer AS key_version
FROM cowork_notices k
LEFT JOIN cowork_errands e ON e.bot_grn = k.by_grn AND e.id = k.errand_id
LEFT JOIN cowork_nodes n ON n.id = k.node_id
LEFT JOIN orgs o ON o.grn = n.org_grn
LEFT JOIN cowork_copies c ON c.id = k.copy_id
LEFT JOIN cowork_shares s ON s.copy_id = k.copy_id AND s.recipient_grn = @who::text
LEFT JOIN cowork_comments m ON m.id = k.comment_id
WHERE (k.user_grn = @who::text OR k.bot_grn = @who::text)
  AND (@org_grn::text = '' OR n.org_grn = @org_grn::text)
  AND (NOT @copies::boolean OR k.node_id IS NULL)
  AND (NOT @unread::boolean OR k.read_at IS NULL)
  AND (CASE WHEN k.node_id IS NOT NULL
        THEN n.trashed_at IS NULL AND EXISTS (SELECT 1 FROM cowork_parties p WHERE p.org_grn = n.org_grn AND p.grn = @who::text AND p.active)
        ELSE c.owner_grn = @who::text OR s.id IS NOT NULL AND cowork_shares_an_org(c.owner_grn, @who::text) END)
  AND (@before_id::text = '' OR k.at < @before OR (k.at = @before AND k.id::text < @before_id::text))
ORDER BY k.at DESC, k.id::text DESC
LIMIT @max;

-- name: UnreadNoticeOrgs :many
-- The organizations the unread notices of a person or a bot are of,
-- empty for those of no organization.
SELECT DISTINCT coalesce(n.org_grn, '')::text AS org_grn
FROM cowork_notices k LEFT JOIN cowork_nodes n ON n.id = k.node_id
WHERE (k.user_grn = @who::text OR k.bot_grn = @who::text) AND k.read_at IS NULL
ORDER BY 1;

-- name: ReadNotices :exec
-- Marks a person's or a bot's notices read: those named, or every one
-- up to the one named. Those that have moved are left as they are,
-- however they are named.
UPDATE cowork_notices k SET read_at = now()
WHERE (k.user_grn = @who::text OR k.bot_grn = @who::text) AND k.read_at IS NULL
  AND (k.id::text = ANY(@ids::text[])
       OR (k.at, k.id::text) <= (SELECT u.at, u.id::text FROM cowork_notices u
                                 WHERE u.id::text = @up_to::text AND (u.user_grn = @who::text OR u.bot_grn = @who::text))
           AND NOT EXISTS (SELECT 1 FROM cowork_nodes n
                           WHERE n.id = k.node_id AND n.org_grn = ANY(@except_orgs::text[])))
  AND NOT EXISTS (SELECT 1 FROM cowork_nodes n
                  WHERE n.id = k.node_id AND n.org_grn = ANY(@moved_orgs::text[]))
  AND (k.node_id IS NOT NULL OR NOT @own_moved::boolean);
