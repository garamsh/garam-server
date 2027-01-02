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
SELECT page_id, switched_on, version, to_all, teams, bots FROM org_skills
WHERE org_grn = @org_grn AND page_id = @page_id;

-- name: LockSkill :one
SELECT page_id, switched_on, version, to_all, teams, bots FROM org_skills
WHERE org_grn = @org_grn AND page_id = @page_id
FOR NO KEY UPDATE;

-- name: CountSkillsOn :one
SELECT count(*) FROM org_skills WHERE org_grn = @org_grn AND switched_on;

-- name: PutSkill :exec
INSERT INTO org_skills (page_id, org_grn, switched_on, version, to_all, teams, bots, changed_by)
VALUES (@page_id, @org_grn, @switched_on, @version, @to_all, @teams, @bots, @changed_by)
ON CONFLICT (page_id) DO UPDATE
SET switched_on = excluded.switched_on, version = excluded.version, to_all = excluded.to_all,
    teams = excluded.teams, bots = excluded.bots, changed_by = excluded.changed_by, changed_at = now();

-- name: DeleteSkill :exec
DELETE FROM org_skills WHERE org_grn = @org_grn AND page_id = @page_id;

-- name: LastSkillVersion :one
SELECT coalesce(max(version), 0)::integer FROM org_skill_versions WHERE page_id = @page_id;

-- name: InsertSkillVersion :exec
INSERT INTO org_skill_versions (page_id, version, org_grn, page_version, applied_by, key_version, name, summary, body,
    source_skill, source_version, source_sha256, source_author, source_repository, source_commit,
    source_license, source_license_text)
VALUES (@page_id, @version, @org_grn, @page_version, @applied_by, @key_version, @name, @summary, @body,
    @source_skill, @source_version, @source_sha256, @source_author, @source_repository, @source_commit,
    @source_license, @source_license_text);

-- name: GetSkillSource :one
-- The public skill a skill was made from, which every version of it
-- carries; no row where it was made from none.
SELECT source_skill, source_version, source_sha256, source_author, source_repository, source_commit,
    source_license, source_license_text
FROM org_skill_versions
WHERE page_id = @page_id AND source_skill IS NOT NULL
ORDER BY version DESC
LIMIT 1;

-- name: HasPublicSkill :one
-- Whether a skill of the organization is made from the public one. The
-- caller holds the organization's row.
SELECT EXISTS (
    SELECT 1 FROM org_skill_versions
    WHERE org_grn = @org_grn AND source_skill = @source_skill::text
)::boolean;

-- name: GetSkillVersion :one
SELECT version, page_version, applied_by, applied_at, key_version, name, summary, body,
    source_skill, source_version, source_sha256, source_author, source_repository, source_commit,
    source_license, source_license_text
FROM org_skill_versions
WHERE org_grn = @org_grn AND page_id = @page_id AND version = @version;

-- name: ListSkillVersions :many
SELECT version, applied_by, applied_at FROM org_skill_versions
WHERE org_grn = @org_grn AND page_id = @page_id
ORDER BY version DESC;

-- name: SkillTeamsThere :many
SELECT grn FROM groups WHERE org_grn = @org_grn AND grn = ANY (@grns::text[]);

-- The bots of names that are the organization's to name: those in its
-- seats, held against leaving while the name is written (garam ADR-0523
-- decision 4).
-- name: HoldSeatedSkillBots :many
SELECT t.bot_grn::text AS grn FROM bot_seats t
WHERE t.org_grn = @org_grn AND t.bot_grn = ANY (@grns::text[])
ORDER BY t.bot_grn
FOR SHARE;

-- Those declared on its clusters, held against a tombstone.
-- name: HoldDeclaredSkillBots :many
SELECT ('grn:' || grn_org(d.instance_grn) || '/iam/bot/' || d.id)::text AS grn
FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
WHERE i.org_grn = @org_grn AND d.kind = 'Bot' AND NOT d.tombstoned
    AND 'grn:' || grn_org(d.instance_grn) || '/iam/bot/' || d.id = ANY (@grns::text[])
ORDER BY d.instance_grn, d.id
FOR SHARE OF d;

-- name: SkillPageExists :one
SELECT EXISTS (SELECT 1 FROM cowork_nodes WHERE id = @id)::boolean;

-- name: InsertSkillEvent :exec
INSERT INTO org_changes (org_grn, event, kind, item, before, after)
VALUES (@org_grn, 'skill_' || @event::text, 'skills', @page_id::uuid::text,
    nullif(jsonb_strip_nulls(jsonb_build_object('on', sqlc.narg('was_on')::boolean,
        'version', sqlc.narg('was_version')::integer,
        'toAll', sqlc.narg('was_to_all')::boolean, 'teams', sqlc.narg('was_teams')::text[],
        'bots', sqlc.narg('was_bots')::text[])), '{}'),
    jsonb_strip_nulls(jsonb_build_object('version', @version::integer, 'on', sqlc.narg('is_on')::boolean,
        'toAll', sqlc.narg('to_all')::boolean, 'teams', sqlc.narg('teams')::text[],
        'bots', sqlc.narg('bots')::text[])));

-- The line of a skill a request made: its page, as it was made.
-- name: InsertSkillCreated :exec
INSERT INTO org_changes (org_grn, kind, item, after)
SELECT n.org_grn, 'skills', n.id::text, nullif(org_change_values(to_jsonb(n)), '{}')
FROM cowork_nodes n
WHERE n.id = @page_id;

-- name: ListSkillOffers :many
-- The one rule of what a bot is given (ADR-0429 decisions 5, 7 and 8,
-- garam ADR-0523),
-- one row for each skill that is on and goes to the bot. A bot declared
-- on a cluster is given the version in use; a bot in a seat the newest
-- version its owner accepted that is not newer, 0 where there is none;
-- any other bot has no row, nor has the bot of a suspended member's
-- seat (ADR-0366 decision 2).
WITH kind AS (
    SELECT EXISTS (
        SELECT 1 FROM placed_bots p WHERE p.grn = @bot_grn::text AND p.org_grn = @org_grn::text
    ) AS declared,
    EXISTS (
        SELECT 1 FROM bot_seats t JOIN registered_bots r ON r.grn = t.bot_grn
        WHERE t.bot_grn = @bot_grn::text AND t.org_grn = @org_grn::text AND r.state = 'active'
            AND NOT principal_suspended(r.org_grn, r.grn)
    ) AS seated
)
SELECT s.page_id, s.version AS in_use, k.seated, s.to_all,
    (@bot_grn::text = ANY (s.bots))::boolean AS named,
    -- The teams it is given through that the bot is in, by GRN.
    ARRAY(
        SELECT g.grn FROM group_members m JOIN groups g ON g.grn = m.group_grn
        WHERE m.member_grn = @bot_grn::text AND g.org_grn = @org_grn::text AND m.group_grn = ANY (s.teams)
        ORDER BY g.grn
    )::text[] AS through,
    (CASE WHEN k.declared THEN s.version ELSE COALESCE((
        SELECT max(a.version) FROM org_skill_acceptances a
        WHERE a.bot_grn = @bot_grn::text AND a.page_id = s.page_id AND a.version <= s.version
    ), 0) END)::integer AS given
FROM org_skills s CROSS JOIN kind k
WHERE s.org_grn = @org_grn::text AND s.switched_on AND (k.declared OR k.seated)
    AND (s.to_all OR @bot_grn::text = ANY (s.bots) OR EXISTS (
        SELECT 1 FROM group_members m WHERE m.member_grn = @bot_grn::text AND m.group_grn = ANY (s.teams)
    ))
ORDER BY (SELECT min(v.applied_at) FROM org_skill_versions v WHERE v.page_id = s.page_id), s.page_id;

-- name: HoldSkillOwner :one
-- Whether the owner is suspended, held against a suspension until what
-- they accept is written.
SELECT (suspended_at IS NOT NULL)::boolean AS suspended FROM org_members
WHERE org_grn = @org_grn AND user_grn = @owner_grn
FOR SHARE;

-- name: HoldSeatBot :one
-- Holds the registration against ending while what its owner accepts is
-- written, so that nothing is written for a bot that has left.
SELECT r.grn FROM registered_bots r
WHERE r.grn = @bot_grn AND r.owner_grn = @owner_grn AND r.state = 'active'
    AND EXISTS (SELECT 1 FROM bot_seats t WHERE t.bot_grn = r.grn AND t.org_grn = @org_grn)
FOR SHARE OF r;

-- name: AcceptSkill :exec
INSERT INTO org_skill_acceptances (bot_grn, page_id, version, accepted_by)
VALUES (@bot_grn, @page_id, @version, @accepted_by)
ON CONFLICT (bot_grn, page_id, version) DO NOTHING;

-- name: EndSkillAcceptancesAbove :exec
-- A version taken up again takes every newer one from every bot.
DELETE FROM org_skill_acceptances WHERE page_id = @page_id AND version > @version;
