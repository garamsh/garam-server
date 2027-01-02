-- Cowork pages (ADR-0356). A page's size is the bytes its row keeps:
-- title, body, properties, sheet and file, each as it is stored.
--
-- What a page says is written sealed alone (decision 7, ADR-0379): a
-- column and its _sealed pair are read together with the row's
-- key_version, at 0 the first in plaintext and past it the second, by
-- the functions of sealed.go. No statement here writes a plaintext
-- column anything but empty.

-- name: MemoryPageID :one
SELECT id FROM cowork_nodes WHERE org_grn = @org_grn AND reserved = 'memory';

-- name: LockMemoryPage :one
SELECT id FROM cowork_nodes WHERE org_grn = @org_grn AND reserved = 'memory' FOR UPDATE;

-- name: InsertMemoryPage :exec
-- The top page the bots' memory is kept under, made with the first
-- page an organization writes and kept from then on.
INSERT INTO cowork_nodes (id, org_grn, parent_id, position, title, kind, reserved, author_grn, editor_grn, size,
                          key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
VALUES (@id, @org_grn, NULL, '0', '', 'page', 'memory', 'garam', 'garam', @size,
        @key_version, @title_sealed, @body_sealed, @properties_sealed, @sheet_sealed, @links_sealed)
ON CONFLICT (org_grn, reserved) WHERE reserved IS NOT NULL DO NOTHING;

-- name: SkillsPageID :one
SELECT id FROM cowork_nodes WHERE org_grn = @org_grn AND reserved = 'skills';

-- name: InsertSkillsPage :exec
-- The top page an organization's skills are written under, made with
-- its first skill and kept from then on (ADR-0429).
INSERT INTO cowork_nodes (id, org_grn, parent_id, position, title, kind, reserved, author_grn, editor_grn, size,
                          key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
VALUES (@id, @org_grn, NULL, @position, '', 'page', 'skills', 'garam', 'garam', @size,
        @key_version, @title_sealed, @body_sealed, @properties_sealed, @sheet_sealed, @links_sealed)
ON CONFLICT (org_grn, reserved) WHERE reserved IS NOT NULL DO NOTHING;

-- name: LastTopPosition :one
-- The position of the last top page, '' where the organization has none.
-- The bots' memory page is hidden and is no sibling.
SELECT coalesce(max(position COLLATE "C"), '')::text FROM cowork_nodes
WHERE org_grn = @org_grn AND parent_id IS NULL AND reserved IS DISTINCT FROM 'memory';

-- name: ListPageChildren :many
-- The children of a page, or of the top where parent is null, outside
-- the trash, by position; (after_position, after_id) is the last one
-- the page before ended at. without_tasks leaves out each task, and
-- everything where the parent is one or is under one. without_files
-- does the same with each file under a page.
WITH RECURSIVE up AS (
    SELECT c.id, c.parent_id, c.kind FROM cowork_nodes c
    WHERE (@without_tasks::boolean OR @without_files::boolean) AND c.id = sqlc.narg('parent')::uuid
    UNION ALL
    SELECT a.id, a.parent_id, a.kind FROM up JOIN cowork_nodes a ON a.id = up.parent_id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.parent_id IS NOT DISTINCT FROM sqlc.narg('parent')::uuid AND n.trashed_at IS NULL
  AND (n.position, n.id) > (@after_position::text, @after_id::uuid)
  AND NOT (@without_tasks::boolean AND EXISTS (
      SELECT 1 FROM cowork_tasks t WHERE t.node_id = n.id OR t.node_id IN (SELECT up.id FROM up)))
  AND NOT (@without_files::boolean AND (n.kind = 'file' AND n.parent_id IS NOT NULL OR EXISTS (
      SELECT 1 FROM up WHERE up.kind = 'file' AND up.parent_id IS NOT NULL)))
ORDER BY n.position COLLATE "C", n.id
LIMIT @max;

-- name: CountPageChildren :one
SELECT count(*)::integer FROM cowork_nodes
WHERE org_grn = @org_grn AND parent_id IS NOT DISTINCT FROM sqlc.narg('parent')::uuid;

-- name: ListPageTrash :many
-- The pages in the trash whose parent is not, the latest trashed first.
-- A page of the bots' memory that a revert took is left out: a memory
-- has no trash, and a version brings the page back.
WITH RECURSIVE mem AS (
    SELECT m.id FROM cowork_nodes m WHERE m.org_grn = @org_grn AND m.reserved = 'memory'
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN mem ON c.parent_id = mem.id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.trashed_at IS NOT NULL AND n.id NOT IN (SELECT id FROM mem)
  AND (n.parent_id IS NULL OR NOT EXISTS (SELECT 1 FROM cowork_nodes p WHERE p.id = n.parent_id AND p.trashed_at IS NOT NULL))
ORDER BY n.trashed_at DESC, n.id
LIMIT @max;

-- name: GetNode :one
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, n.body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, n.body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, true::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.id = @id;

-- name: LockNode :one
-- A page locked to be changed. The lock lets a write of another page
-- that names this one go on, which FOR UPDATE does not: a page's rows
-- name the page above it. The file is left out: see NodeFile.
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, n.body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, n.body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, true::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       ''::text AS media_type, NULL::bytea AS media_type_sealed, 0::integer AS file_key_version, 0::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       NULL::uuid AS file_id, 0::integer AS blob_key_version, NULL::bytea AS blob_name, NULL::bytea AS blob_type, 0::bigint AS blob_size
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.id = @id
FOR NO KEY UPDATE OF n;

-- name: LockNodeToDelete :one
-- A page locked to be deleted, against the writes that name it too.
SELECT id FROM cowork_nodes WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: PageAncestors :many
-- The pages above a page, the nearest first.
WITH RECURSIVE up AS (
    SELECT p.id, p.parent_id, p.reserved, p.title, p.title_sealed, p.key_version, 1 AS depth FROM cowork_nodes c JOIN cowork_nodes p ON p.id = c.parent_id
    WHERE c.org_grn = @org_grn AND c.id = @id
    UNION ALL
    SELECT p.id, p.parent_id, p.reserved, p.title, p.title_sealed, p.key_version, up.depth + 1 FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT id, reserved, title, title_sealed, key_version FROM up ORDER BY depth;

-- name: DecidingList :one
-- The page whose list decides who reads a page, where it is a list: the
-- nearest scope, the page's own or that of a page above it.
SELECT n.id FROM cowork_nodes c JOIN cowork_nodes n ON n.id = cowork_deciding_page(c.id)
WHERE c.org_grn = @org_grn AND c.id = @id AND n.scope = 'listed';

-- name: PageMaker :one
-- Who made a page, as a person, whether it has no scope of its own, and
-- whether it has a list of its own.
SELECT coalesce(cowork_author_person(n.author_grn), '')::text AS maker, (n.scope IS NULL)::boolean AS follows,
       (n.scope IS NOT NULL AND (n.scope = 'listed' OR EXISTS (
           SELECT 1 FROM cowork_shares s WHERE s.node_id = n.id AND NOT s.page_only)))::boolean AS own
FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = @id;

-- name: ScopeChain :many
-- A page and the pages above it, the nearest first, each with its scope,
-- empty for one that follows.
WITH RECURSIVE up AS (
    SELECT c.id, c.parent_id, c.scope, 1 AS depth FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @id
    UNION ALL
    SELECT p.id, p.parent_id, p.scope, up.depth + 1 FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT id, coalesce(scope, '')::text AS scope FROM up ORDER BY depth;

-- name: ScopeShares :many
-- The lists of pages.
SELECT node_id, recipient_grn, role, from_author FROM cowork_shares
WHERE node_id = ANY(@ids::uuid[]) AND NOT page_only ORDER BY node_id, shared_at, recipient_grn;

-- name: ScopeParties :many
-- The members of an organization who are not suspended, and its active
-- bots.
SELECT DISTINCT grn, bot FROM cowork_parties WHERE org_grn = @org_grn AND active ORDER BY grn;

-- name: ScopeTeams :many
-- Who is in each team of an organization, a registered bot where its
-- owner is in the team too, as the policy feed says it
-- (policy_entity_state).
SELECT m.group_grn, m.member_grn FROM group_members m JOIN groups g ON g.grn = m.group_grn
LEFT JOIN registered_bots b ON b.grn = m.member_grn
WHERE g.org_grn = @org_grn AND (b.grn IS NULL
   OR EXISTS (SELECT 1 FROM group_members o WHERE o.group_grn = m.group_grn AND o.member_grn = b.owner_grn))
ORDER BY m.group_grn, m.member_grn;

-- name: ScopeFollowers :many
-- A page and the pages under it that follow it, in the trash or not: who
-- wrote each, whether they read it for that now, whom a share of the page
-- alone names, and its public link with the list it was published under.
WITH RECURSIVE down AS (
    SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @id
    UNION ALL
    SELECT c.id FROM down JOIN cowork_nodes c ON c.org_grn = @org_grn AND c.parent_id = down.id WHERE c.scope IS NULL
)
SELECT n.id, (n.trashed_at IS NOT NULL)::boolean AS trashed, n.author_keeps, coalesce(cowork_author_person(n.author_grn), '')::text AS author,
       coalesce(cowork_page_author(n.id), '')::text AS keeps,
       ARRAY(SELECT s.recipient_grn FROM cowork_shares s WHERE s.node_id = n.id AND s.page_only ORDER BY 1)::text[] AS alone,
       (p.node_id IS NOT NULL)::boolean AS published, coalesce(p.restricted, '{}')::uuid[] AS restricted
FROM down JOIN cowork_nodes n ON n.id = down.id LEFT JOIN cowork_publications p ON p.node_id = n.id ORDER BY n.id;

-- name: SetNodeScope :exec
-- Gives a page a scope, or has it follow the one above where scope is
-- empty.
UPDATE cowork_nodes SET scope = nullif(@scope::text, '') WHERE id = @id AND org_grn = @org_grn;

-- name: SetAuthorKeeps :exec
UPDATE cowork_nodes SET author_keeps = @keeps WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]) AND author_keeps <> @keeps;

-- name: EndPublications :exec
DELETE FROM cowork_publications WHERE org_grn = @org_grn AND node_id = ANY(@ids::uuid[]);

-- name: KeepPublications :exec
-- Has the public links of pages hold under the list that decides them
-- now.
UPDATE cowork_publications SET restricted = @restricted::uuid[] WHERE org_grn = @org_grn AND node_id = ANY(@ids::uuid[]);

-- name: StampKey :one
SELECT key FROM cowork_stamp_key;

-- name: CoworkDefaultRole :one
-- The role every member of an organization holds on its pages.
SELECT cowork_default_role FROM orgs WHERE grn = @org_grn;

-- name: ListedWithin :many
-- The pages shared only to those listed among a page and the pages
-- under it, in the trash or not.
WITH RECURSIVE sub AS (
    SELECT c.id, c.listed_only FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @id
    UNION ALL
    SELECT c.id, c.listed_only FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
SELECT id FROM sub WHERE listed_only ORDER BY id;

-- name: PageManaged :one
-- Whether a member manages the page (cowork.no_manager).
SELECT EXISTS (SELECT 1 FROM cowork_managers(@id::uuid));

-- name: RevokeSubtreePublications :exec
-- Takes a page and every page under it off their public links.
WITH RECURSIVE sub AS (
    SELECT r.id FROM cowork_nodes r WHERE r.org_grn = @org_grn AND r.id = @id
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
DELETE FROM cowork_publications p USING sub WHERE p.node_id = sub.id AND p.org_grn = @org_grn;

-- name: PageInsertPosition :one
-- Where a page goes among the children of
-- parent: after the sibling after_id, first where after_id is the zero
-- UUID. before is the position of the sibling that follows, '' where
-- none does. The bots' memory page is hidden and stands at '0', before
-- which nothing sorts, so it is not a sibling that follows.
SELECT coalesce((SELECT a.position FROM cowork_nodes a WHERE a.org_grn = @org_grn AND a.id = @after_id), '')::text AS after_position,
       coalesce((SELECT min(b.position COLLATE "C") FROM cowork_nodes b
                 WHERE b.org_grn = @org_grn AND b.parent_id IS NOT DISTINCT FROM sqlc.narg('parent')::uuid
                   AND b.id <> @moving::uuid
                   AND b.reserved IS DISTINCT FROM 'memory'
                   AND (@after_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid
                        OR b.position COLLATE "C" > (SELECT a.position FROM cowork_nodes a WHERE a.org_grn = @org_grn AND a.id = @after_id))), '')::text AS before_position,
       EXISTS (SELECT 1 FROM cowork_nodes a WHERE a.org_grn = @org_grn AND a.id = @after_id
               AND a.parent_id IS NOT DISTINCT FROM sqlc.narg('parent')::uuid)::boolean AS after_found;

-- name: SiblingsTiedAfter :many
-- The siblings under parent that hold position and are listed after
-- after_id, in the order they are listed.
SELECT id FROM cowork_nodes
WHERE org_grn = @org_grn AND parent_id IS NOT DISTINCT FROM sqlc.narg('parent')::uuid
  AND position = @position AND id > @after_id AND id <> @moving::uuid
ORDER BY id FOR UPDATE;

-- name: RespacePage :exec
-- Moves a page among its siblings without changing what it shows, so no
-- version is made of it.
UPDATE cowork_nodes SET position = @position WHERE org_grn = @org_grn AND id = @id;

-- name: InsertNode :one
-- outside says that what it is made from bears the mark of outside words.
-- What it bears then is by who writes too.
INSERT INTO cowork_nodes (id, org_grn, parent_id, position, title, kind, author_grn, editor_grn, size, file_id, outside,
                          key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed, links_sealed)
VALUES (@id, @org_grn, sqlc.narg('parent'), @position, '', @kind, @author_grn, @author_grn, 0, sqlc.narg('file_id'), @outside::boolean,
        @key_version, @title_sealed, @body_sealed, @properties_sealed, @sheet_sealed, @links_sealed)
RETURNING id, created_at, changed_at, coalesce(outside, true)::boolean AS outside;

-- name: RefreshNodeSize :one
-- A page's size, read off what its row and its file keep.
UPDATE cowork_nodes
SET size = CASE WHEN key_version > 0
                THEN octet_length(title_sealed) + octet_length(body_sealed) + octet_length(properties_sealed) + octet_length(sheet_sealed)
                ELSE octet_length(title) + octet_length(body) + octet_length(properties::text) + coalesce(octet_length(sheet::text), 0) END
         + coalesce((SELECT coalesce(octet_length(f.data_sealed), octet_length(f.data)) FROM cowork_files f WHERE f.node_id = cowork_nodes.id), 0)
WHERE id = @id
RETURNING size;

-- name: InsertNodeVersion :exec
-- A version of a page. It is of now where at is null, and opened_at is
-- set on an automatic one: the time given, or now where opens is set.
-- Its file is the page's, unless an earlier server kept one in
-- cowork_files since. A past version kept again has the file of the one
-- its changes were taken into: a new file is a version none are.
INSERT INTO cowork_node_versions (node_id, version, kind, title, parent_id, body, properties, editor_grn, size, at, opened_at, file_id,
                                  key_version, title_sealed, body_sealed, properties_sealed, sheet_sealed)
VALUES (@node_id, @version, @kind, '', sqlc.narg('parent'), '', '{}', @editor_grn, @size,
        coalesce(sqlc.narg('at')::timestamptz, clock_timestamp()),
        coalesce(sqlc.narg('opened_at')::timestamptz, CASE WHEN @opens::boolean THEN clock_timestamp() END),
        (SELECT CASE WHEN n.version > @version
                     THEN (SELECT v.file_id FROM cowork_node_versions v WHERE v.node_id = n.id AND v.version > @version ORDER BY v.version LIMIT 1)
                     WHEN NOT EXISTS (SELECT 1 FROM cowork_files f WHERE f.node_id = n.id) THEN n.file_id END
         FROM cowork_nodes n WHERE n.id = @node_id),
        @key_version, @title_sealed, @body_sealed, @properties_sealed, @sheet_sealed);

-- name: SetNodeVersion :exec
-- Writes a version under one key version with its name, and closes it:
-- later changes make their own.
UPDATE cowork_node_versions
SET title = '', body = '', properties = '{}', sheet = NULL, size = @size, opened_at = NULL,
    key_version = @key_version, title_sealed = @title_sealed, body_sealed = @body_sealed, properties_sealed = @properties_sealed,
    sheet_sealed = @sheet_sealed, name = sqlc.narg('name')
WHERE node_id = @node_id AND version = @version;

-- name: OpenVersion :one
-- The automatic version of a page later changes are still taken into,
-- where version is one: when it opened, its kind, and what the page
-- said in the version before it.
SELECT v.kind, v.opened_at::timestamptz AS opened_at, coalesce(p.version, 0)::integer AS before,
       coalesce(p.body, '')::text AS body_before, p.body_sealed, coalesce(p.key_version, 0)::integer AS key_version
FROM cowork_node_versions v
LEFT JOIN LATERAL (SELECT b.version, b.body, b.body_sealed, b.key_version FROM cowork_node_versions b WHERE b.node_id = v.node_id AND b.version < v.version
                   ORDER BY b.version DESC LIMIT 1) p ON true
WHERE v.node_id = @node_id AND v.version = @version
  AND v.opened_at > clock_timestamp() - sqlc.arg('lasts_seconds')::double precision * interval '1 second';

-- name: DeleteNodeVersion :exec
DELETE FROM cowork_node_versions WHERE node_id = @node_id AND version = @version;

-- name: VersionFrom :one
-- The first version kept at version or after it.
SELECT v.version, v.kind, v.title, v.parent_id, v.body, v.properties, v.sheet,
       v.key_version, v.title_sealed, v.body_sealed, v.properties_sealed, v.sheet_sealed, true::boolean AS has_body, v.editor_grn, v.name, v.at, v.file_id
FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.version >= @version
ORDER BY v.version LIMIT 1;

-- name: VersionAtMoment :one
-- The version a page stood at at a moment, 0 where it was not made yet.
SELECT greatest(
    (SELECT coalesce(max(v.version), 0) FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.at <= @at),
    (SELECT coalesce(max(c.version), 0) FROM cowork_changes c WHERE c.node_id = @node_id AND c.at <= @at))::integer AS version;

-- name: KeptVersionUntil :one
-- The last version kept at a version or before it, 0 where none is.
SELECT coalesce(max(v.version), 0)::integer AS version FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.version <= @version;

-- name: TrashedAtMoment :one
-- Whether the last of a page's own trips to the trash and out of it by
-- a moment was one to it. No later change takes those versions over.
SELECT coalesce((SELECT v.kind = 'trash' FROM cowork_node_versions v
                 WHERE v.node_id = @node_id AND v.kind IN ('trash', 'restore') AND v.at <= @at
                 ORDER BY v.version DESC LIMIT 1), false)::boolean AS trashed;

-- name: PageAndChildren :many
-- A page and the pages right under it, in the trash or not.
SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND (c.id = @id OR c.parent_id = @id) ORDER BY c.id;

-- name: AccessStamp :one
-- One value that changes with the restrictions, the shares and the
-- places of pages and of the pages above the page root.
WITH RECURSIVE up AS (
    SELECT c.id, c.parent_id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @root
    UNION ALL
    SELECT p.id, p.parent_id FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT coalesce(md5(string_agg(concat_ws(' ', n.id, coalesce(n.parent_id::text, '-'), coalesce(n.scope, '-'), n.author_keeps,
           (SELECT string_agg(s.recipient_grn || '=' || s.role || CASE WHEN s.page_only THEN '=page' ELSE '' END, ',' ORDER BY s.recipient_grn, s.page_only) FROM cowork_shares s WHERE s.node_id = n.id)),
           ';' ORDER BY n.id)), '')::text AS stamp
FROM cowork_nodes n WHERE n.org_grn = @org_grn AND (n.id = ANY(@ids::uuid[]) OR n.id IN (SELECT id FROM up));

-- name: InsertChange :exec
-- One change to a page, at the time the version it made was kept.
INSERT INTO cowork_changes (id, node_id, version, revision, by_grn, cause, cause_page, cause_version, cause_at, cause_principal, note, was, key_version, at, errand_id)
SELECT @id, v.node_id, v.version, sqlc.narg('revision'), @by_grn, sqlc.narg('cause'), sqlc.narg('cause_page'), sqlc.narg('cause_version'),
       sqlc.narg('cause_at'), sqlc.narg('cause_principal'), sqlc.narg('note'), sqlc.narg('was'), @key_version, v.at, sqlc.narg('errand_id')
FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.version = @version;

-- name: ListChanges :many
-- The changes that made the versions after one and up to another, the
-- first first.
SELECT id, version, revision, by_grn, cause, cause_page, cause_version, cause_at, cause_principal, note, was, key_version, marker, at
FROM cowork_changes
WHERE node_id = @node_id AND version > @after_version AND version <= @through
ORDER BY version, seq;

-- name: VersionAuthors :many
-- Whose changes each version of a page holds, those since the version
-- before it, the first to change first.
WITH v AS (
    SELECT w.version, lag(w.version, 1, 0) OVER (ORDER BY w.version) AS after
    FROM cowork_node_versions w WHERE w.node_id = @node_id
)
SELECT v.version, c.by_grn FROM v JOIN cowork_changes c
    ON c.node_id = @node_id AND c.version > v.after AND c.version <= v.version AND NOT c.marker
GROUP BY v.version, c.by_grn ORDER BY v.version, min(c.seq);

-- name: ErrandAuthors :many
-- The bots that changed a page on an errand, and whose each was, by the
-- version each change made, the errand a bot wrote on last after its
-- others.
SELECT c.version, e.bot_grn, e.bot_name, e.bot_look, e.owner_grn, coalesce(u.nickname, '')::text AS owner_name
FROM cowork_changes c JOIN cowork_errands e ON e.bot_grn = c.by_grn AND e.id = c.errand_id
LEFT JOIN users u ON u.grn = e.owner_grn
WHERE c.node_id = @node_id AND NOT c.marker AND c.version > @after_version AND c.version <= @through
GROUP BY c.version, e.owner_grn, e.id, u.nickname
ORDER BY c.version, max(c.seq);

-- name: TaskErrandChanges :many
-- The changes of a page made on an errand that is no page's, which the
-- base signs, by the version each change made.
SELECT c.version, c.by_grn, c.errand_id::uuid AS errand_id
FROM cowork_changes c
WHERE c.node_id = @node_id AND NOT c.marker AND c.version > @after_version AND c.version <= @through
  AND c.errand_id IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM cowork_errands e WHERE e.bot_grn = c.by_grn AND e.id = c.errand_id)
GROUP BY c.version, c.by_grn, c.errand_id
ORDER BY c.version, max(c.seq);

-- name: SaidChanges :many
-- The changes of a page whose writer said what they were for.
SELECT id, version, by_grn, cause, cause_page, cause_version, cause_at, cause_principal, note, key_version, at
FROM cowork_changes WHERE node_id = @node_id AND (cause IS NOT NULL OR note IS NOT NULL)
ORDER BY version, seq;

-- name: ChangesOfVersion :many
-- The changes a kept version holds: those since the one kept before it.
SELECT id, version, revision, by_grn, cause, cause_page, cause_version, cause_at, cause_principal, note, was, key_version, marker, at
FROM cowork_changes c
WHERE c.node_id = @node_id AND c.version <= @version
  AND c.version > coalesce((SELECT max(v.version) FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.version < @version), 0)
ORDER BY version, seq;

-- name: RevisionAt :one
-- The live revision a page stood at in a version: 0, what its live text
-- began at, where none of the changes up to it was one to that text.
SELECT coalesce(max(revision), 0)::bigint AS revision FROM cowork_changes WHERE node_id = @node_id AND version <= @version;

-- name: UnkeptVersions :one
-- Whether changes after a version were made before each was kept.
SELECT EXISTS (
    SELECT 1 FROM cowork_node_versions v WHERE v.node_id = @node_id AND v.version > @version
      AND NOT EXISTS (SELECT 1 FROM cowork_changes c WHERE c.node_id = v.node_id AND c.version = v.version AND NOT c.marker)
)::boolean AS unkept;

-- name: Subtree :many
-- A page and the pages under it, in the trash or not, each after the
-- page above it.
WITH RECURSIVE sub AS (
    SELECT r.id, 0 AS depth FROM cowork_nodes r WHERE r.org_grn = @org_grn AND r.id = @id
    UNION ALL
    SELECT c.id, sub.depth + 1 FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
SELECT n.id, n.parent_id, n.version, n.trashed_at FROM sub JOIN cowork_nodes n ON n.id = sub.id
ORDER BY sub.depth, n.position COLLATE "C", n.id
LIMIT @max;

-- name: SetPageTrashed :exec
-- One page into the trash or out of it, with what is under it as it is.
UPDATE cowork_nodes SET trashed_at = CASE WHEN @trashed::boolean THEN now() END WHERE org_grn = @org_grn AND id = @id;

-- name: UpdateNode :one
UPDATE cowork_nodes
SET title = '', body = '', properties = '{}', sheet = NULL, links = '{}',
    key_version = @key_version, title_sealed = @title_sealed, body_sealed = @body_sealed, properties_sealed = @properties_sealed,
    sheet_sealed = @sheet_sealed, links_sealed = @links_sealed,
    editor_grn = @editor_grn, version = @version, changed_at = now()
WHERE org_grn = @org_grn AND id = @id
RETURNING changed_at, coalesce(outside, true)::boolean AS outside;

-- name: ChildProperties :many
SELECT id, properties, properties_sealed, key_version FROM cowork_nodes WHERE org_grn = @org_grn AND parent_id = @parent ORDER BY id FOR NO KEY UPDATE;

-- name: SetNodeContent :exec
-- What a page says, written under one key version, its version and its
-- times as they were.
UPDATE cowork_nodes
SET title = '', body = '', properties = '{}', sheet = NULL, links = '{}',
    key_version = @key_version, title_sealed = @title_sealed, body_sealed = @body_sealed, properties_sealed = @properties_sealed,
    sheet_sealed = @sheet_sealed, links_sealed = @links_sealed
WHERE org_grn = @org_grn AND id = @id;

-- name: ReadChildProperties :many
SELECT id, properties, properties_sealed, key_version FROM cowork_nodes WHERE org_grn = @org_grn AND parent_id = @parent ORDER BY id;

-- name: NodesReach :many
-- Who the lists and shares of each page and of the pages above it reach.
SELECT id, cowork_reach(id) AS reach FROM cowork_nodes WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: NodeSheets :many
SELECT id, sheet, sheet_sealed, key_version FROM cowork_nodes WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: LockMoves :exec
-- Serializes what changes where an organization's pages are and who the
-- lists on them reach, until the end of the transaction: a move, a
-- restriction, a list, a public link, the trash, a delete, and a member
-- or a team that goes, which takes the same lock (cowork_keep_a_manager,
-- LockPages in internal/org). Each then reads what it was asked about as it stands.
-- Whatever locks more pages than one and the page it is under holds it
-- too, so where the pages are stands while it locks them, from the top
-- down.
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

-- name: MovePage :exec
UPDATE cowork_nodes
SET parent_id = sqlc.narg('parent'), position = @position, editor_grn = @editor_grn,
    version = version + 1, changed_at = now()
WHERE org_grn = @org_grn AND id = @id;

-- name: LockSubtree :many
-- Locks a page and every page under it to be changed, each after the
-- page above it: a page locked is neither restricted, moved nor given a
-- page under it until the caller's transaction ends.
WITH RECURSIVE sub AS (
    SELECT r.id, 0 AS depth FROM cowork_nodes r WHERE r.org_grn = @org_grn AND r.id = @id
    UNION ALL
    SELECT c.id, sub.depth + 1 FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
SELECT n.id FROM sub JOIN cowork_nodes n ON n.id = sub.id
ORDER BY sub.depth, n.id
FOR NO KEY UPDATE OF n;

-- name: SetSubtreeTrashed :execrows
-- A page and everything under it into the trash, or out of it where
-- trashed is false. A page already in the trash keeps the time it went,
-- and a page that went before its root did stays in the trash when the
-- root comes out.
WITH RECURSIVE sub AS (
    SELECT r.id FROM cowork_nodes r WHERE r.org_grn = @org_grn AND r.id = @id
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
UPDATE cowork_nodes n
SET trashed_at = CASE WHEN @trashed::boolean THEN coalesce(n.trashed_at, now()) END
FROM sub WHERE n.id = sub.id AND n.org_grn = @org_grn
  AND (@trashed::boolean OR n.trashed_at = (SELECT t.trashed_at FROM cowork_nodes t WHERE t.org_grn = @org_grn AND t.id = @id));

-- name: MarkTrashed :exec
UPDATE cowork_nodes
SET editor_grn = @editor_grn, version = version + 1, changed_at = now()
WHERE org_grn = @org_grn AND id = @id;

-- name: DeleteNode :execrows
DELETE FROM cowork_nodes WHERE org_grn = @org_grn AND id = @id;

-- name: ListNodeVersions :many
SELECT v.version, v.kind, v.title, v.parent_id, ''::text AS body, v.properties, v.sheet,
       v.key_version, v.title_sealed, NULL::bytea AS body_sealed, v.properties_sealed, v.sheet_sealed, false::boolean AS has_body, v.editor_grn, v.name, v.at, v.file_id
FROM cowork_node_versions v JOIN cowork_nodes n ON n.id = v.node_id
WHERE n.org_grn = @org_grn AND v.node_id = @node_id
ORDER BY v.version DESC;

-- name: GetNodeVersion :one
SELECT v.version, v.kind, v.title, v.parent_id, v.body, v.properties, v.sheet,
       v.key_version, v.title_sealed, v.body_sealed, v.properties_sealed, v.sheet_sealed, true::boolean AS has_body, v.editor_grn, v.name, v.at, v.file_id
FROM cowork_node_versions v JOIN cowork_nodes n ON n.id = v.node_id
WHERE n.org_grn = @org_grn AND v.node_id = @node_id AND v.version = @version;

-- name: PageSheets :many
-- The sheets of the pages that can be a folder, at any depth: the pages
-- with one. Sheets are sealed, so which of them is marked is read off
-- each once it is open.
SELECT id, sheet, sheet_sealed, key_version FROM cowork_nodes
WHERE org_grn = @org_grn AND kind = 'page' AND trashed_at IS NULL AND reserved IS NULL
  AND (sheet IS NOT NULL OR sheet_sealed IS NOT NULL);

-- name: ListRecentPages :many
-- The pages that changed last, without bodies, the latest first: none in
-- the trash, none of the bots' memory, no task and nothing under one, no
-- drawer, and no file under a page that is none (ADR-0416). drawers are
-- the drawers' ids. (after_at, after_id) is the last page a read opened.
WITH RECURSIVE out_of_it AS (
    (SELECT c.id FROM cowork_nodes c JOIN cowork_nodes m ON c.parent_id = m.id WHERE m.org_grn = @org_grn AND m.reserved = 'memory'
     UNION ALL
     SELECT t.node_id FROM cowork_tasks t JOIN cowork_nodes c ON c.id = t.node_id WHERE c.org_grn = @org_grn)
    UNION
    SELECT c.id FROM cowork_nodes c JOIN out_of_it o ON c.parent_id = o.id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.trashed_at IS NULL AND n.reserved IS NULL
  AND (@after_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid
       OR (n.changed_at, n.id) < (@after_at::timestamptz, @after_id::uuid))
  AND NOT EXISTS (SELECT 1 FROM out_of_it o WHERE o.id = n.id)
  AND n.id <> ALL(@drawers::uuid[])
  AND (n.kind <> 'file' OR n.parent_id IS NULL OR n.parent_id = ANY(@drawers::uuid[]))
ORDER BY n.changed_at DESC, n.id DESC
LIMIT @max;

-- name: ListFilePages :many
-- The pages that are files, without bodies, the latest change first:
-- none in the trash and none of the bots' memory. (after_at, after_id)
-- is the last page a read opened.
WITH RECURSIVE mem AS (
    SELECT m.id FROM cowork_nodes m WHERE m.org_grn = @org_grn AND m.reserved = 'memory'
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN mem ON c.parent_id = mem.id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.kind = 'file' AND n.trashed_at IS NULL AND n.reserved IS NULL
  AND (@after_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid
       OR (n.changed_at, n.id) < (@after_at::timestamptz, @after_id::uuid))
  AND NOT EXISTS (SELECT 1 FROM mem WHERE mem.id = n.id)
ORDER BY n.changed_at DESC, n.id DESC
LIMIT @max;

-- name: ScanPages :many
-- The pages outside the trash and the bots' memory, but for those garam
-- keeps, the latest change first, that a search, a backlink read or the agenda opens (ADR-0356
-- decisions 5 and 6): the server keeps no plaintext index of them.
-- (after_at, after_id) is the last page a read opened.
WITH RECURSIVE mem AS (
    SELECT m.id FROM cowork_nodes m WHERE m.org_grn = @org_grn AND m.reserved = 'memory'
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN mem ON c.parent_id = mem.id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, n.body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, n.body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, true::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       ''::text AS media_type, NULL::bytea AS media_type_sealed, 0::integer AS file_key_version, 0::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       NULL::uuid AS file_id, 0::integer AS blob_key_version, NULL::bytea AS blob_name, NULL::bytea AS blob_type, 0::bigint AS blob_size
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.trashed_at IS NULL AND n.reserved IS NULL AND n.id NOT IN (SELECT id FROM mem)
  AND (@after_id::uuid = '00000000-0000-0000-0000-000000000000'::uuid
       OR (n.changed_at, n.id) < (@after_at::timestamptz, @after_id::uuid))
ORDER BY n.changed_at DESC, n.id DESC
LIMIT @max;

-- name: ListMemoryPages :many
-- Every page under a bot's home page, with bodies, the latest change
-- first: what a search of the bot's memory opens.
WITH RECURSIVE sub AS (
    SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.parent_id = @home
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id WHERE c.org_grn = @org_grn
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, n.body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, n.body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, true::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       ''::text AS media_type, NULL::bytea AS media_type_sealed, 0::integer AS file_key_version, 0::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       NULL::uuid AS file_id, 0::integer AS blob_key_version, NULL::bytea AS blob_name, NULL::bytea AS blob_type, 0::bigint AS blob_size
FROM cowork_nodes n JOIN sub ON sub.id = n.id
WHERE n.trashed_at IS NULL
ORDER BY n.changed_at DESC, n.id DESC
LIMIT @max;

-- name: RememberedPages :many
-- What is under the home pages of bots, the oldest first.
WITH RECURSIVE sub AS (
    SELECT c.id, h.author_grn AS bot_grn
    FROM cowork_nodes m JOIN cowork_nodes h ON h.parent_id = m.id JOIN cowork_nodes c ON c.parent_id = h.id
    WHERE m.org_grn = ANY(@orgs::text[]) AND m.reserved = 'memory' AND h.author_grn = ANY(@bots::text[])
    UNION ALL
    SELECT c.id, sub.bot_grn FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id
)
SELECT sub.bot_grn, n.id, n.key_version, n.title, n.title_sealed, n.body, n.body_sealed, n.version, n.created_at, n.changed_at
FROM cowork_nodes n JOIN sub ON sub.id = n.id
WHERE n.trashed_at IS NULL
  AND (sqlc.narg('after')::timestamptz IS NULL OR (n.created_at, n.id) > (sqlc.narg('after')::timestamptz, @after_id::uuid))
ORDER BY n.created_at, n.id
LIMIT @max;

-- name: BotRemembering :one
-- The bot of those named in whose memory a page is, but for its home.
WITH RECURSIVE up AS (
    SELECT c.parent_id FROM cowork_nodes c WHERE c.id = @id
    UNION ALL
    SELECT p.parent_id FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT h.author_grn FROM up JOIN cowork_nodes h ON h.id = up.parent_id JOIN cowork_nodes m ON m.id = h.parent_id AND m.reserved = 'memory'
WHERE h.author_grn = ANY(@bots::text[]);

-- name: LockMemoryTree :exec
-- Holds what is under a home page, so that nothing is put under it.
WITH RECURSIVE sub AS (
    SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.parent_id = @home
    UNION ALL
    SELECT c.id FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id
)
SELECT n.id FROM cowork_nodes n JOIN sub ON sub.id = n.id ORDER BY n.id FOR UPDATE OF n;

-- name: MemoryTree :many
-- What is under a home page, a page before those under it.
WITH RECURSIVE sub AS (
    SELECT c.id, c.parent_id, c.version, 1 AS depth FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.parent_id = @home
    UNION ALL
    SELECT c.id, c.parent_id, c.version, sub.depth + 1 FROM cowork_nodes c JOIN sub ON c.parent_id = sub.id
)
SELECT id, parent_id, version FROM sub ORDER BY depth, id;

-- name: GetNodeFile :one
SELECT f.data, f.data_sealed, f.key_version FROM cowork_files f JOIN cowork_nodes n ON n.id = f.node_id
WHERE n.org_grn = @org_grn AND f.node_id = @node_id;

-- name: CoworkUsage :one
-- The bytes the organization's pages hold: each page's are counted as
-- its rows are written.
SELECT coalesce(sum(b.bytes), 0)::bigint AS bytes FROM cowork_page_bytes b WHERE b.org_grn = @org_grn;

-- name: ListPageTree :many
-- Every page outside the trash and the bots' memory, with the memory
-- page itself, without bodies, parents before the pages under them by
-- position. without_tasks leaves out each task and what is under it,
-- and without_files each file under a page and what is under that.
WITH RECURSIVE out_of_it AS (
    (SELECT c.id FROM cowork_nodes c JOIN cowork_nodes m ON c.parent_id = m.id WHERE m.org_grn = @org_grn AND m.reserved = 'memory'
     UNION ALL
     SELECT t.node_id FROM cowork_tasks t JOIN cowork_nodes c ON c.id = t.node_id WHERE @without_tasks::boolean AND c.org_grn = @org_grn
     UNION ALL
     SELECT c.id FROM cowork_nodes c
     WHERE @without_files::boolean AND c.org_grn = @org_grn AND c.kind = 'file' AND c.parent_id IS NOT NULL)
    UNION
    SELECT c.id FROM cowork_nodes c JOIN out_of_it o ON c.parent_id = o.id
)
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.org_grn = @org_grn AND n.trashed_at IS NULL
  -- NOT IN stops being hashed once the set outgrows work_mem, and the
  -- read then grows with the square of the files left out.
  AND NOT EXISTS (SELECT 1 FROM out_of_it o WHERE o.id = n.id)
ORDER BY n.position COLLATE "C", n.id
LIMIT @max;

-- name: ListPageDescendants :many
-- Every page under a page, outside the trash.
WITH RECURSIVE under AS (
    SELECT c.id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.parent_id = @id::uuid AND c.trashed_at IS NULL
    UNION
    SELECT c.id FROM cowork_nodes c JOIN under u ON c.parent_id = u.id
    WHERE c.org_grn = @org_grn AND c.trashed_at IS NULL
)
SELECT id FROM under;

-- name: ListNodePins :many
SELECT n.id, n.parent_id, n.position, n.title, n.kind, n.reserved, ''::text AS body, n.properties, n.sheet,
       n.links, n.key_version, n.title_sealed, NULL::bytea AS body_sealed, n.properties_sealed, n.sheet_sealed, n.links_sealed, false::boolean AS has_body, n.trashed_at,
       n.author_grn, n.editor_grn, n.version, n.size, n.created_at, n.changed_at,
       coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_pins p JOIN cowork_nodes n ON n.id = p.node_id LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE p.org_grn = @org_grn AND n.trashed_at IS NULL AND n.reserved IS DISTINCT FROM 'memory'
ORDER BY p.pinned_at;

-- name: PinNode :exec
INSERT INTO cowork_pins (node_id, org_grn) VALUES (@node_id, @org_grn)
ON CONFLICT (node_id) DO NOTHING;

-- name: UnpinNode :exec
DELETE FROM cowork_pins WHERE node_id = @node_id AND org_grn = @org_grn;

-- name: CountNodePins :one
SELECT count(*)::integer FROM cowork_pins WHERE org_grn = @org_grn;

-- name: BotHome :one
-- A bot's home page under the bots' memory (ADR-0295, ADR-0356
-- decision 10): the one page there whose author is the bot.
SELECT h.id FROM cowork_nodes h
WHERE h.org_grn = @org_grn AND h.parent_id = @memory AND h.author_grn = @bot_grn
ORDER BY h.created_at, h.id LIMIT 1;

-- name: ListRuns :many
SELECT r.id, r.bot, r.at, r.outcome, r.note, r.note_sealed, r.key_version FROM cowork_runs r JOIN cowork_nodes n ON n.id = r.node_id
WHERE n.org_grn = @org_grn AND r.node_id = @node_id ORDER BY r.seq;

-- name: InsertRun :exec
INSERT INTO cowork_runs (id, node_id, seq, bot, at, outcome, key_version, note_sealed)
SELECT @id, n.id, coalesce((SELECT max(m.seq) FROM cowork_runs m WHERE m.node_id = n.id), 0) + 1, @bot, @at, @outcome, @key_version, @note_sealed
FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = @node_id;

-- name: TrimRuns :exec
-- Keeps the latest keep runs of a page.
DELETE FROM cowork_runs r USING cowork_nodes n WHERE n.id = r.node_id AND n.org_grn = @org_grn AND r.node_id = @node_id AND r.seq <= (SELECT coalesce(max(m.seq), 0) FROM cowork_runs m WHERE m.node_id = @node_id) - @keep::integer;

-- name: DeleteNodeWakes :exec
DELETE FROM cowork_wakes WHERE node_id = @node_id;

-- name: InsertNodeWake :exec
INSERT INTO cowork_wakes (id, node_id, who, at, key_version, who_sealed) VALUES (@id, @node_id, '', @at, @key_version, @who_sealed);

-- name: LockDueWakes :many
-- The wakes whose time came, held so that two processes never take one
-- (ADR-0295); one is deleted once it is opened. Those under a space key
-- named beside its organization do not count, so that a key that does
-- not open holds back no other's.
SELECT w.id, n.org_grn, w.node_id, w.who, w.who_sealed, w.key_version, w.at
FROM cowork_wakes w JOIN cowork_nodes n ON n.id = w.node_id
WHERE w.at <= now()
    AND (n.org_grn, w.key_version) NOT IN (SELECT unnest(@past_orgs::text[]), unnest(@past_versions::integer[]))
ORDER BY w.at LIMIT @max FOR UPDATE OF w SKIP LOCKED;

-- name: DeleteWakes :exec
DELETE FROM cowork_wakes WHERE id = ANY(@ids::uuid[]);

-- name: RoomParticipants :many
-- Who of ids is a member or an active registered bot of the
-- organization, with their name; a bot is not one (ADR-0293).
SELECT u.grn::text AS id, u.nickname::text AS name, false::boolean AS bot
FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = ANY(@ids::text[])
UNION ALL
SELECT b.grn::text, b.name::text, true::boolean
FROM registered_bots b
WHERE b.org_grn = @org_grn AND b.state = 'active' AND b.grn = ANY(@ids::text[]);

-- name: JoinableParticipants :many
-- Every member and active registered bot of the organization, the
-- people first, by name.
SELECT p.id::text AS id, p.name::text AS name, p.bot::boolean AS bot, p.look FROM (
    SELECT u.grn AS id, u.nickname AS name, false AS bot, NULL::jsonb AS look
    FROM org_members m JOIN users u ON u.grn = m.user_grn WHERE m.org_grn = @org_grn
    UNION ALL
    SELECT b.grn, b.name, true, b.look FROM registered_bots b WHERE b.org_grn = @org_grn AND b.state = 'active'
) p
ORDER BY p.bot, p.name, p.id
LIMIT @max;

-- name: ListRoomMembers :many
-- Who is in a room, the first added first. One who has left the
-- organization since keeps their place and the name they had.
SELECT r.member_grn::text AS id, coalesce(u.nickname, b.name, '')::text AS name, (b.grn IS NOT NULL)::boolean AS bot, b.look
FROM cowork_room_members r
LEFT JOIN users u ON u.grn = r.member_grn
LEFT JOIN registered_bots b ON b.grn = r.member_grn
WHERE r.room_id = @room_id
ORDER BY r.added_at, r.member_grn;

-- name: KeepRoomMembers :exec
DELETE FROM cowork_room_members WHERE room_id = @room_id AND NOT (member_grn = ANY(@keep::text[]));

-- name: AddRoomMember :exec
INSERT INTO cowork_room_members (room_id, member_grn) VALUES (@room_id, @member_grn) ON CONFLICT DO NOTHING;

-- name: CountRoomMembers :one
SELECT count(*)::int AS members FROM cowork_room_members WHERE room_id = @room_id;

-- name: InRoom :one
SELECT EXISTS (
    SELECT 1 FROM cowork_room_members r JOIN cowork_nodes n ON n.id = r.room_id
    WHERE n.org_grn = @org_grn AND r.room_id = @room_id AND r.member_grn = @member_grn
)::boolean AS found;

-- name: InsertRoomMessage :one
INSERT INTO cowork_room_messages (id, room_id, sender_grn, body, key_version, body_sealed)
VALUES (@id, @room_id, @sender_grn, '', @key_version, @body_sealed)
RETURNING id, seq, sent_at;

-- name: RoomMessages :many
-- A page of a room read newest first, one more than a page long, so the
-- store can tell whether an older page exists. before is a seq, 0 for
-- the latest.
SELECT id, seq, sender_grn, body, body_sealed, key_version, sent_at FROM cowork_room_messages
WHERE room_id = @room_id AND (@before::bigint = 0 OR seq < @before)
ORDER BY seq DESC LIMIT @max;

-- name: InsertMeeting :one
INSERT INTO cowork_meetings (room_id, page_id, note_taker, started_by)
VALUES (@room_id, @page_id, sqlc.narg('note_taker'), @started_by)
RETURNING id, started_at;

-- name: ListMeetings :many
-- A room's meetings, the one on now first, then the latest started.
SELECT m.id, m.room_id, m.page_id, p.title, p.title_sealed, p.key_version, coalesce(m.note_taker, '')::text AS note_taker, m.started_by,
       m.started_at, m.ended_at
FROM cowork_meetings m JOIN cowork_nodes p ON p.id = m.page_id
WHERE m.room_id = @room_id
ORDER BY (m.ended_at IS NULL) DESC, m.started_at DESC
LIMIT @max;

-- name: LockMeeting :one
SELECT m.id, m.room_id, m.page_id, p.title, p.title_sealed, p.key_version, coalesce(m.note_taker, '')::text AS note_taker, m.started_by,
       m.started_at, m.ended_at
FROM cowork_meetings m JOIN cowork_nodes p ON p.id = m.page_id
WHERE m.room_id = @room_id AND m.id = @id
FOR UPDATE OF m;

-- name: EndMeeting :one
UPDATE cowork_meetings SET ended_at = now() WHERE id = @id RETURNING ended_at;

-- Sharing, publishing and shared copies (ADR-0299). A share names an
-- organization's node or a personal page's copy, never both; who it is
-- shared with is a person or a registered bot by GRN, named here from
-- what users and registered_bots keep.

-- name: ListNodeShares :many
SELECT s.id, s.recipient_grn, coalesce(g.name, cowork_name(s.recipient_grn), '')::text AS name,
       (grn_type(s.recipient_grn) = 'bot')::boolean AS bot, s.role, s.shared_by, s.shared_at, s.page_only, s.from_author
FROM cowork_shares s
LEFT JOIN groups g ON g.grn = s.recipient_grn
WHERE s.node_id = @node_id
ORDER BY s.shared_at, s.recipient_grn, s.page_only;

-- name: SharePrincipals :many
-- Who of ids a page of the organization may be shared with: a member, an
-- active bot or a team of it, with their name.
SELECT p.id::text AS id, p.name::text AS name, p.bot::boolean AS bot FROM (
    SELECT DISTINCT a.grn AS id, a.name AS name, a.bot AS bot FROM cowork_parties a
    WHERE a.org_grn = @org_grn AND (a.active OR NOT a.bot) AND a.grn = ANY(@ids::text[])
    UNION ALL
    SELECT g.grn, g.name, false FROM groups g
    WHERE g.org_grn = @org_grn AND g.grn = ANY(@ids::text[])
) p;

-- name: ShareRecipients :many
-- Every member, active bot and team of the organization a page may be
-- shared with, the people first, then the teams, by name.
SELECT p.id::text AS id, p.name::text AS name, p.bot::boolean AS bot FROM (
    SELECT u.grn AS id, u.nickname AS name, false AS bot, 0 AS rank
    FROM org_members m JOIN users u ON u.grn = m.user_grn WHERE m.org_grn = @org_grn
    UNION ALL
    SELECT DISTINCT b.grn, b.name, true, 2 FROM cowork_parties b WHERE b.org_grn = @org_grn AND b.bot AND b.active
    UNION ALL
    SELECT g.grn, g.name, false, 1 FROM groups g WHERE g.org_grn = @org_grn
) p
ORDER BY p.rank, p.name, p.id
LIMIT @max;

-- name: NodeListedOnly :one
SELECT listed_only FROM cowork_nodes WHERE id = @id AND org_grn = @org_grn;

-- name: OwnNodes :many
-- Which of ids hold access of their own, shared with someone or shared
-- only to those listed, and whether someone other than caller is among
-- those it is shared with.
SELECT n.id,
       EXISTS (SELECT 1 FROM cowork_shares s
               WHERE s.node_id = n.id AND s.recipient_grn <> @caller::text) AS shared
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[])
  AND (n.scope IS NOT NULL OR EXISTS (SELECT 1 FROM cowork_shares s WHERE s.node_id = n.id));

-- name: ManagerCandidates :many
-- The members who may manage a page: the owners and admins of its
-- organization, and whoever the scope that decides the page gives
-- manage, by name or through a team. Those named by a share come
-- first, so a bound on the answer drops the roles' before them.
WITH up AS (
    SELECT cowork_deciding_page(c.id) AS id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = @id
), named AS (
    SELECT s.recipient_grn AS who FROM up JOIN cowork_shares s ON s.node_id = up.id AND s.role = 'manage'
    UNION
    SELECT m.member_grn FROM up JOIN cowork_shares s ON s.node_id = up.id AND s.role = 'manage'
    JOIN group_members m ON m.group_grn = s.recipient_grn
)
SELECT o.user_grn FROM org_members o LEFT JOIN named ON named.who = o.user_grn
WHERE o.org_grn = @org_grn AND o.suspended_at IS NULL
  AND (named.who IS NOT NULL OR o.role IN ('owner', 'admin'))
ORDER BY (named.who IS NULL), (o.role <> 'owner'), o.created_at, o.user_grn
LIMIT @most::int;

-- name: KeepNodeShares :exec
DELETE FROM cowork_shares WHERE node_id = @node_id AND NOT page_only AND NOT (recipient_grn = ANY(@keep::text[]));

-- name: KeepPageShares :exec
DELETE FROM cowork_shares WHERE node_id = @node_id AND page_only AND NOT (recipient_grn = ANY(@keep::text[]));

-- name: PutNodeShare :exec
INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by, from_author) VALUES (@node_id, @recipient_grn, @role, @shared_by, @from_author)
ON CONFLICT (node_id, recipient_grn, page_only) DO UPDATE SET role = EXCLUDED.role, from_author = EXCLUDED.from_author;

-- name: SetPageShare :exec
-- Changes the role of a share of a page alone. None is made any more.
UPDATE cowork_shares SET role = @role WHERE node_id = @node_id AND recipient_grn = @recipient_grn AND page_only;

-- name: GetPublication :one
SELECT token, published_by, published_at FROM cowork_publications WHERE node_id = @node_id;

-- name: InsertPublication :exec
-- The link keeps the restrictions the page was under when its manager
-- published it. Published again, it keeps the ones of now.
INSERT INTO cowork_publications (node_id, org_grn, token, published_by, restricted)
VALUES (@node_id, @org_grn, @token, @published_by, @restricted::uuid[])
ON CONFLICT (node_id) DO UPDATE SET restricted = EXCLUDED.restricted;

-- name: DeletePublication :exec
DELETE FROM cowork_publications WHERE node_id = @node_id AND org_grn = @org_grn;

-- name: GetPublished :one
-- A published page, while it is a page outside the trash.
SELECT n.title, n.title_sealed, n.body, n.body_sealed, n.key_version, n.kind, (n.trashed_at IS NOT NULL)::boolean AS trashed,
       n.id AS page_id, n.org_grn, n.parent_id, o.name AS org_name, n.changed_at, p.restricted
FROM cowork_publications p JOIN cowork_nodes n ON n.id = p.node_id JOIN orgs o ON o.grn = n.org_grn
WHERE p.token = @token;

-- name: ParticipantName :one
-- A person's nickname or a bot's name, for what they just wrote.
SELECT coalesce((SELECT u.nickname FROM users u WHERE u.grn = @grn), (SELECT b.name FROM registered_bots b WHERE b.grn = @grn), '')::text AS name,
       EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = @grn)::boolean AS bot;

-- name: ListCopies :many
SELECT id, owner_grn, source, name, ''::text AS body, key_version, name_sealed, NULL::bytea AS body_sealed, false::boolean AS has_body, version, editor_grn, size, changed_at, synced_at
FROM cowork_copies WHERE owner_grn = @owner_grn
ORDER BY source;

-- name: CopiesUsage :one
SELECT coalesce(sum(size), 0)::bigint AS bytes FROM cowork_copies WHERE owner_grn = @owner_grn;

-- name: GetCopy :one
SELECT id, owner_grn, source, name, body, key_version, name_sealed, body_sealed, true::boolean AS has_body, version, editor_grn, size, changed_at, synced_at
FROM cowork_copies WHERE owner_grn = @owner_grn AND source = @source;

-- name: LockCopy :one
SELECT id, owner_grn, source, name, body, key_version, name_sealed, body_sealed, true::boolean AS has_body, version, editor_grn, size, changed_at, synced_at
FROM cowork_copies WHERE owner_grn = @owner_grn AND source = @source FOR UPDATE;

-- name: LockCopyByID :one
SELECT id, owner_grn, source, name, body, key_version, name_sealed, body_sealed, true::boolean AS has_body, version, editor_grn, size, changed_at, synced_at
FROM cowork_copies WHERE id = @id FOR UPDATE;

-- name: InsertCopy :exec
INSERT INTO cowork_copies (id, owner_grn, source, name, body, editor_grn, key_version, name_sealed, body_sealed)
VALUES (@id, @owner_grn, @source, '', '', @owner_grn, @key_version, @name_sealed, @body_sealed);

-- name: UpdateCopy :exec
-- A new version of a copy; synced is set when its owner's PC sent it.
UPDATE cowork_copies
SET name = '', body = '', key_version = @key_version, name_sealed = @name_sealed, body_sealed = @body_sealed,
    editor_grn = @editor_grn, version = version + 1, changed_at = now(),
    synced_at = CASE WHEN @synced::boolean THEN now() ELSE synced_at END
WHERE id = @id;

-- name: RefreshCopySize :one
-- A copy's size: its name, body and comments with their places.
UPDATE cowork_copies
SET size = coalesce(octet_length(name_sealed), octet_length(name)) + coalesce(octet_length(body_sealed), octet_length(body))
         + coalesce((SELECT sum(coalesce(octet_length(k.body_sealed), octet_length(k.body)) + coalesce(octet_length(k.place), 0)) FROM cowork_comments k WHERE k.copy_id = cowork_copies.id), 0)
WHERE cowork_copies.id = @id
RETURNING size;

-- name: DeleteCopy :execrows
DELETE FROM cowork_copies WHERE owner_grn = @owner_grn AND source = @source;

-- name: ListCopyShares :many
SELECT s.id, s.recipient_grn, coalesce(u.nickname, b.name, '')::text AS name, (b.grn IS NOT NULL)::boolean AS bot,
       s.role, s.shared_by, s.shared_at, s.page_only
FROM cowork_shares s
LEFT JOIN users u ON u.grn = s.recipient_grn
LEFT JOIN registered_bots b ON b.grn = s.recipient_grn
WHERE s.copy_id = @copy_id
ORDER BY s.shared_at, s.recipient_grn;

-- name: KeepCopyShares :exec
DELETE FROM cowork_shares WHERE copy_id = @copy_id AND NOT (recipient_grn = ANY(@keep::text[]));

-- name: PutCopyShare :exec
INSERT INTO cowork_shares (copy_id, recipient_grn, role, shared_by) VALUES (@copy_id, @recipient_grn, @role, @shared_by)
ON CONFLICT (copy_id, recipient_grn) DO UPDATE SET role = EXCLUDED.role;

-- name: CopyRecipients :many
-- Who the owner may share a personal page with: the other members and
-- the active registered bots of the organizations the owner is in, each
-- once, with the first organization (by slug) that reaches them; ids
-- narrows it to those named, none where ids is empty and narrow is set.
SELECT DISTINCT ON (p.id) p.id::text AS id, p.name::text AS name, p.bot::boolean AS bot, p.org_grn::text AS org_grn
FROM (
    SELECT u.grn AS id, u.nickname AS name, false AS bot, m.org_grn
    FROM org_members mine JOIN org_members m ON m.org_grn = mine.org_grn JOIN users u ON u.grn = m.user_grn
    WHERE mine.user_grn = @owner_grn AND m.user_grn <> @owner_grn
    UNION ALL
    SELECT b.grn, b.name, true, b.org_grn
    FROM org_members mine JOIN registered_bots b ON b.org_grn = mine.org_grn
    WHERE mine.user_grn = @owner_grn AND b.state = 'active'
) p
WHERE NOT @narrow::boolean OR p.id = ANY(@ids::text[])
ORDER BY p.id, p.org_grn
LIMIT @max;

-- name: ReadableCopies :many
-- Those of the copies that the reader owns, or was shared while its
-- owner and they are both active in one organization.
SELECT c.id, c.owner_grn, c.name, c.name_sealed, c.key_version, c.changed_at
FROM cowork_copies c
WHERE c.id = ANY(@ids::uuid[]) AND (c.owner_grn = @reader_grn::text
  OR (cowork_shares_an_org(c.owner_grn, @reader_grn::text)
    AND EXISTS (SELECT 1 FROM cowork_shares s WHERE s.copy_id = c.id AND s.recipient_grn = @reader_grn::text)));

-- name: ListSharedWith :many
-- The pages shared with a recipient, the latest shared first: a node
-- while it is outside the trash and the recipient is still a member or
-- an active bot of its organization, and a copy while its owner and the
-- recipient are both active in one organization. Of a share of a page
-- and one of it alone, the first is listed.
SELECT s.id, s.role, s.shared_at, (s.node_id IS NOT NULL)::boolean AS is_node, s.node_id,
       coalesce(n.org_grn, '')::text AS org_grn, coalesce(o.name, '')::text AS org_name,
       coalesce(c.owner_grn, s.shared_by)::text AS owner_grn, coalesce(ou.nickname, '')::text AS owner_name,
       coalesce(n.title, c.name)::text AS name, coalesce(n.title_sealed, c.name_sealed) AS name_sealed,
       coalesce(n.key_version, c.key_version)::integer AS key_version, s.copy_id, coalesce(n.version, c.version)::integer AS version,
       coalesce(n.changed_at, c.changed_at)::timestamptz AS changed_at
FROM cowork_shares s
LEFT JOIN cowork_nodes n ON n.id = s.node_id
LEFT JOIN cowork_copies c ON c.id = s.copy_id
LEFT JOIN orgs o ON o.grn = n.org_grn
LEFT JOIN users ou ON ou.grn = coalesce(c.owner_grn, s.shared_by)
WHERE s.recipient_grn = @recipient_grn
  AND NOT (s.page_only AND EXISTS (SELECT 1 FROM cowork_shares w
           WHERE w.node_id = s.node_id AND w.recipient_grn = s.recipient_grn AND NOT w.page_only))
  AND (cowork_shares_an_org(c.owner_grn, s.recipient_grn) OR (
        n.trashed_at IS NULL
        AND (EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = n.org_grn AND m.user_grn = s.recipient_grn AND m.suspended_at IS NULL)
          OR EXISTS (SELECT 1 FROM cowork_parties b WHERE b.grn = s.recipient_grn AND b.org_grn = n.org_grn AND b.bot AND b.active))))
ORDER BY s.shared_at DESC, s.id
LIMIT @max;

-- name: GetShareOf :one
-- One share of a recipient, with what it shares.
SELECT s.id, s.role, s.shared_at, s.node_id, s.copy_id, coalesce(n.org_grn, '')::text AS org_grn,
       coalesce(o.name, '')::text AS org_name, coalesce(n.kind, '')::text AS kind, (n.trashed_at IS NOT NULL)::boolean AS trashed,
       n.parent_id,
       coalesce(c.owner_grn, s.shared_by)::text AS owner_grn, coalesce(ou.nickname, '')::text AS owner_name,
       coalesce(cowork_shares_an_org(c.owner_grn, s.recipient_grn) OR EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = n.org_grn AND m.user_grn = s.recipient_grn AND m.suspended_at IS NULL)
          OR EXISTS (SELECT 1 FROM cowork_parties b WHERE b.grn = s.recipient_grn AND b.org_grn = n.org_grn AND b.bot AND b.active), false)::boolean AS reaches
FROM cowork_shares s
LEFT JOIN cowork_nodes n ON n.id = s.node_id
LEFT JOIN cowork_copies c ON c.id = s.copy_id
LEFT JOIN orgs o ON o.grn = n.org_grn
LEFT JOIN users ou ON ou.grn = coalesce(c.owner_grn, s.shared_by)
WHERE s.id = @id AND s.recipient_grn = @recipient_grn;

-- name: LiveState :one
-- A node's Yjs state as folded so far (ADR-0338).
SELECT state, state_sealed, key_version, revision FROM cowork_live_states WHERE node_id = @node_id;

-- name: LiveUpdates :many
-- The updates kept after a revision and up to another, whoever made
-- them.
SELECT revision, data, data_sealed, key_version, editor_grn, at FROM cowork_live_updates
WHERE node_id = @node_id AND revision > @after AND revision <= @through ORDER BY revision;

-- name: LiveCheckpoint :one
-- The last state folded at a revision or before it, and whether it was
-- kept by a fold.
SELECT s.state, s.state_sealed, s.key_version, s.revision, s.kept FROM (
    SELECT l.state, l.state_sealed, l.key_version, l.revision, false AS kept FROM cowork_live_states l WHERE l.node_id = @node_id
    UNION ALL
    SELECT c.state, c.state, c.key_version, c.revision, true FROM cowork_live_checkpoints c WHERE c.node_id = @node_id
) s
WHERE s.revision <= sqlc.arg('revision')::bigint
ORDER BY s.revision DESC LIMIT 1;

-- name: LiveRevision :one
-- The revision a page's live text stands at, -1 where nobody has
-- changed it since the page was made.
SELECT coalesce(greatest((SELECT max(s.revision) FROM cowork_live_states s WHERE s.node_id = @node_id),
                         (SELECT max(u.revision) FROM cowork_live_updates u WHERE u.node_id = @node_id)), -1)::bigint AS revision;

-- name: PagesPastHistory :many
-- The pages after one that hold updates older than history lasts.
SELECT DISTINCT u.node_id FROM cowork_live_updates u
WHERE u.at < clock_timestamp() - sqlc.arg('lasts_seconds')::double precision * interval '1 second' AND u.node_id > @after
ORDER BY u.node_id LIMIT @max;

-- name: LockPageForHistory :one
-- A page locked to forget its past, no row where a write holds it.
SELECT org_grn FROM cowork_nodes WHERE id = @id FOR NO KEY UPDATE SKIP LOCKED;

-- name: HistoryCut :one
-- The last revision older than history lasts with none after it that
-- is, -1 where there is none.
SELECT coalesce(max(u.revision), -1)::bigint AS revision FROM cowork_live_updates u
WHERE u.node_id = @node_id AND u.revision < coalesce((
    SELECT min(r.revision) FROM cowork_live_updates r
    WHERE r.node_id = @node_id AND r.at >= clock_timestamp() - sqlc.arg('lasts_seconds')::double precision * interval '1 second'
), 9223372036854775807);

-- name: PutLiveCheckpoint :exec
INSERT INTO cowork_live_checkpoints (node_id, revision, state, key_version) VALUES (@node_id, @revision, @state, @key_version)
ON CONFLICT (node_id, revision) DO NOTHING;

-- name: DeletePastUpdates :exec
DELETE FROM cowork_live_updates WHERE node_id = @node_id AND revision <= @through;

-- name: DeletePastCheckpoints :exec
DELETE FROM cowork_live_checkpoints WHERE node_id = @node_id AND revision < @before;

-- name: InsertLiveCheckpoint :exec
-- Keeps the state a fold goes on from: the first there is, and then one
-- where the last kept is every revisions behind it.
INSERT INTO cowork_live_checkpoints (node_id, revision, state, key_version)
SELECT @node_id, @revision, @state, @key_version
WHERE NOT EXISTS (SELECT 1 FROM cowork_live_checkpoints c
                  WHERE c.node_id = @node_id AND c.revision > sqlc.arg('revision')::bigint - sqlc.arg('every')::bigint);

-- name: SinceEditorWrote :one
-- How many seconds ago an editor last changed a page's live text.
SELECT extract(epoch FROM clock_timestamp() - u.at)::double precision AS seconds
FROM cowork_live_updates u WHERE u.node_id = @node_id AND u.editor_grn = @editor_grn
ORDER BY u.revision DESC LIMIT 1;

-- name: BlockMarks :many
-- The blocks bots are writing on a page now.
SELECT bot_grn, block, until FROM cowork_block_marks
WHERE node_id = @node_id AND until > clock_timestamp()
ORDER BY bot_grn, until, block;

-- name: PutBlockMarks :exec
INSERT INTO cowork_block_marks (node_id, block, bot_grn, until)
SELECT @node_id, b.block, @bot_grn, statement_timestamp() + sqlc.arg('seconds')::double precision * interval '1 second'
FROM unnest(@blocks::text[]) AS b(block)
ON CONFLICT (node_id, block) DO UPDATE SET bot_grn = EXCLUDED.bot_grn, until = EXCLUDED.until;

-- name: DeletePastBlockMarks :exec
DELETE FROM cowork_block_marks WHERE node_id = @node_id AND until <= clock_timestamp();

-- name: AdmitBotWrite :execrows
-- Counts a write of a bot, unless it wrote max times in the last
-- minute.
INSERT INTO cowork_bot_writes AS w (org_grn, bot_grn, at) VALUES (@org_grn, @bot_grn, ARRAY[clock_timestamp()])
ON CONFLICT (org_grn, bot_grn) DO UPDATE
SET at = array_append(ARRAY(SELECT t FROM unnest(w.at) t WHERE t > clock_timestamp() - interval '1 minute'), clock_timestamp())
WHERE cardinality(ARRAY(SELECT t FROM unnest(w.at) t WHERE t > clock_timestamp() - interval '1 minute')) < @max::integer;

-- name: PutNotices :exec
-- Tells the members among whom, and, where owner is set, the person
-- whose bot made it, of a change someone else made, in place of what
-- they were told of the page before.
INSERT INTO cowork_notices (node_id, user_grn, by_grn, kind, errand_id)
SELECT @node_id, m.user_grn, @by_grn, @kind, sqlc.narg('errand_id') FROM org_members m
WHERE m.org_grn = @org_grn AND m.user_grn <> @by_grn
  AND (m.user_grn = ANY(@whom::text[])
       OR (@owner::boolean AND m.user_grn = (SELECT b.owner_grn FROM registered_bots b WHERE b.grn = @by_grn)))
ON CONFLICT (node_id, user_grn) WHERE comment_id IS NULL
DO UPDATE SET id = gen_random_uuid(), by_grn = EXCLUDED.by_grn, kind = EXCLUDED.kind, errand_id = EXCLUDED.errand_id,
    at = now(), read_at = NULL;

-- name: InsertLiveState :exec
INSERT INTO cowork_live_states (node_id, state, revision, key_version, state_sealed) VALUES (@node_id, '', 0, @key_version, @state_sealed);

-- name: InsertLiveUpdate :exec
INSERT INTO cowork_live_updates (node_id, revision, data, editor_grn, key_version, data_sealed)
VALUES (@node_id, @revision, '', @editor_grn, @key_version, @data_sealed);

-- name: LiveUpdateAt :one
-- The update kept at a revision.
SELECT u.data, u.data_sealed, u.key_version, n.org_grn FROM cowork_live_updates u JOIN cowork_nodes n ON n.id = u.node_id
WHERE u.node_id = @node_id AND u.revision = @revision;

-- name: AnnounceLive :exec
-- Tells every process listening that a node kept an update. The
-- notification is sent when the transaction commits.
SELECT pg_notify('garam_live_update', @payload::text);

-- name: FoldLiveState :exec
-- The state takes in every update through revision.
UPDATE cowork_live_states SET state = '', key_version = @key_version, state_sealed = @state_sealed, revision = @revision
WHERE node_id = @node_id;

-- name: HeldPageTitles :many
-- The titles of those of the pages a member reaches that are outside the
-- trash: a page under the bots' memory is left out, and the memory page
-- itself is not.
WITH RECURSIVE up AS (
    SELECT c.id AS page, c.parent_id, false AS in_memory FROM cowork_nodes c
    WHERE c.org_grn = @org_grn AND c.id = ANY(@ids::uuid[])
    UNION ALL
    SELECT up.page, p.parent_id, coalesce(p.reserved = @memory::text, false) FROM up JOIN cowork_nodes p ON p.id = up.parent_id
)
SELECT n.id, n.title, n.title_sealed, n.key_version, n.kind, n.changed_at
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.id = ANY(@ids::uuid[]) AND n.trashed_at IS NULL
  AND (n.reserved IS NOT NULL OR NOT EXISTS (SELECT 1 FROM up WHERE up.page = n.id AND up.in_memory));

-- name: MarkedPages :many
-- Which of the pages bear the mark of outside words.
SELECT id, coalesce(outside, true)::boolean AS outside FROM cowork_nodes WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: PageToGive :one
SELECT n.kind, (n.trashed_at IS NOT NULL)::boolean AS trashed, (n.reserved IS NOT NULL)::boolean AS reserved
FROM cowork_nodes n WHERE n.org_grn = @org_grn AND n.id = @id FOR UPDATE;

-- name: GetDraftKey :one
SELECT id, draft_key, key_version FROM cowork_draft_keys WHERE org_grn = $1 AND user_grn = $2;

-- A second first asking finds the pair taken and leaves the key made by
-- the first.
-- name: InsertDraftKey :exec
INSERT INTO cowork_draft_keys (id, org_grn, user_grn, draft_key, key_version)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (org_grn, user_grn) DO NOTHING;

-- UnknownPhotos are those of the named photos that have no row.
-- name: UnknownPhotos :many
SELECT named.id::text AS id FROM unnest(sqlc.arg('ids')::text[]) AS named(id)
WHERE NOT EXISTS (SELECT 1 FROM user_photos p WHERE p.id = named.id);
