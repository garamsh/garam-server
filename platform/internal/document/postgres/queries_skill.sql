-- What an organization has applied of its skills (garam ADR-0429). A
-- write locks the organization's row, then the skill's page, then the
-- skill's row.

-- name: LockSkillsOf :one
-- Serializes what changes an organization's skills, so that two do not
-- switch on past the bound together.
SELECT grn FROM orgs WHERE grn = @org_grn FOR NO KEY UPDATE;

-- name: ListSkillPages :many
SELECT id, created_at FROM cowork_nodes
WHERE org_grn = @org_grn AND parent_id = @parent_id AND kind = 'page' AND trashed_at IS NULL;

-- name: ListAppliedSkills :many
-- made_at is when the page was made, or when the skill was first
-- applied where the page is gone.
SELECT s.page_id,
       coalesce(n.created_at, (SELECT min(v.applied_at) FROM org_skill_versions v WHERE v.page_id = s.page_id))::timestamptz AS made_at,
       (n.id IS NOT NULL)::boolean AS there, n.trashed_at
FROM org_skills s LEFT JOIN cowork_nodes n ON n.id = s.page_id
WHERE s.org_grn = @org_grn;

-- name: GetSkill :one
SELECT page_id, switched_on, version, to_all, teams FROM org_skills
WHERE org_grn = @org_grn AND page_id = @page_id;

-- name: LockSkill :one
SELECT page_id, switched_on, version, to_all, teams FROM org_skills
WHERE org_grn = @org_grn AND page_id = @page_id
FOR NO KEY UPDATE;

-- name: CountSkillsOn :one
SELECT count(*) FROM org_skills WHERE org_grn = @org_grn AND switched_on;

-- name: PutSkill :exec
INSERT INTO org_skills (page_id, org_grn, switched_on, version, to_all, teams, changed_by)
VALUES (@page_id, @org_grn, @switched_on, @version, @to_all, @teams, @changed_by)
ON CONFLICT (page_id) DO UPDATE
SET switched_on = excluded.switched_on, version = excluded.version, to_all = excluded.to_all,
    teams = excluded.teams, changed_by = excluded.changed_by, changed_at = now();

-- name: DeleteSkill :exec
DELETE FROM org_skills WHERE org_grn = @org_grn AND page_id = @page_id;

-- name: LastSkillVersion :one
SELECT coalesce(max(version), 0)::integer FROM org_skill_versions WHERE page_id = @page_id;

-- name: InsertSkillVersion :exec
INSERT INTO org_skill_versions (page_id, version, org_grn, page_version, applied_by, key_version, name, summary, body)
VALUES (@page_id, @version, @org_grn, @page_version, @applied_by, @key_version, @name, @summary, @body);

-- name: GetSkillVersion :one
SELECT version, page_version, applied_by, applied_at, key_version, name, summary, body
FROM org_skill_versions
WHERE org_grn = @org_grn AND page_id = @page_id AND version = @version;

-- name: ListSkillVersions :many
SELECT version, applied_by, applied_at FROM org_skill_versions
WHERE org_grn = @org_grn AND page_id = @page_id
ORDER BY version DESC;

-- name: SkillTeamsThere :many
SELECT grn FROM groups WHERE org_grn = @org_grn AND grn = ANY (@grns::text[]);

-- name: SkillPageExists :one
SELECT EXISTS (SELECT 1 FROM cowork_nodes WHERE id = @id)::boolean;

-- name: InsertSkillEvent :exec
INSERT INTO audit_skill_events (org_grn, page_id, version, event)
VALUES (@org_grn, @page_id, @version, @event);
