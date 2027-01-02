-- What an organization's own file has of Cowork (ADR-0479), a page at a
-- time.

-- name: ExportPages :many
-- The pages after one, by ID, so that each is read once however the
-- tree is moved meanwhile. tasked says that something is kept of a task
-- the page is or was.
SELECT n.id,
       EXISTS (SELECT 1 FROM cowork_comments c WHERE c.node_id = n.id) AS commented,
       (EXISTS (SELECT 1 FROM cowork_tasks t WHERE t.node_id = n.id)
        OR EXISTS (SELECT 1 FROM cowork_task_moves m WHERE m.node_id = n.id)
        OR EXISTS (SELECT 1 FROM cowork_questions q WHERE q.node_id = n.id)
        OR EXISTS (SELECT 1 FROM cowork_runs r WHERE r.node_id = n.id))::boolean AS tasked
FROM cowork_nodes n
WHERE n.org_grn = @org_grn AND n.id > @after
ORDER BY n.id LIMIT @most;

-- name: ExportPlaces :many
-- The pages ids and every page above one of them.
WITH RECURSIVE up AS (
    SELECT c.id, c.parent_id FROM cowork_nodes c WHERE c.org_grn = @org_grn AND c.id = ANY(@ids::uuid[])
    UNION
    SELECT p.id, p.parent_id FROM cowork_nodes p JOIN up ON p.id = up.parent_id
)
SELECT n.id, n.parent_id, coalesce(n.reserved, '')::text AS reserved, n.title, n.title_sealed, n.key_version,
       (n.trashed_at IS NOT NULL)::boolean AS trashed, n.listed_only, coalesce(n.scope, '')::text AS scope,
       n.author_keeps
FROM up JOIN cowork_nodes n ON n.id = up.id;

-- name: ExportComments :many
SELECT k.id, k.thread_id, k.seq, k.author_grn, k.body, k.body_sealed, k.place, k.key_version, k.created_at, k.edited_at, k.deleted,
       k.resolved_by, k.resolved_at
FROM cowork_comments k
WHERE k.node_id = @node_id AND k.seq > @after
ORDER BY k.seq LIMIT @most;

-- name: ExportTask :one
SELECT t.moved_at, t.done_at,
       ARRAY(SELECT p.who_grn FROM cowork_task_people p WHERE p.node_id = t.node_id ORDER BY p.who_grn)::text[] AS people
FROM cowork_tasks t WHERE t.node_id = @node_id;

-- Programs read the names of the rows below (orgexport.FormatVersion).

-- name: ExportShares :many
SELECT s.id::text AS key, json_build_object('document', s.node_id, 'with', s.recipient_grn, 'role', s.role, 'pageOnly', s.page_only,
    'fromAuthor', s.from_author,
    'sharedBy', s.shared_by, 'sharedAt', s.shared_at) AS value
FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
WHERE n.org_grn = @org_grn AND s.id > @after::uuid
ORDER BY s.id LIMIT @most;

-- name: ExportSkills :many
SELECT s.page_id::text AS key, json_build_object('document', s.page_id, 'on', s.switched_on, 'version', s.version, 'toAll', s.to_all,
    'teams', s.teams, 'changedBy', s.changed_by, 'changedAt', s.changed_at) AS value
FROM org_skills s
WHERE s.org_grn = @org_grn AND s.page_id > @after::uuid
ORDER BY s.page_id LIMIT @most;

-- name: ExportSkillVersions :many
SELECT v.page_id, v.version FROM org_skill_versions v
WHERE v.org_grn = @org_grn AND (v.page_id, v.version) > (@after_page::uuid, @after_version::integer)
ORDER BY v.page_id, v.version LIMIT @most;

-- name: ExportSkillAcceptances :many
SELECT (a.page_id || '/' || lpad(a.version::text, 10, '0') || '/' || a.bot_grn)::text AS key, json_build_object('document', a.page_id,
    'version', a.version, 'bot', a.bot_grn, 'acceptedBy', a.accepted_by, 'acceptedAt', a.accepted_at) AS value
FROM org_skill_acceptances a JOIN org_skills s ON s.page_id = a.page_id
WHERE s.org_grn = @org_grn AND (a.page_id || '/' || lpad(a.version::text, 10, '0') || '/' || a.bot_grn) COLLATE "C" > @after::text
ORDER BY (a.page_id || '/' || lpad(a.version::text, 10, '0') || '/' || a.bot_grn) COLLATE "C" LIMIT @most;
