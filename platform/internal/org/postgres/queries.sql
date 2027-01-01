-- Writes the organization and an installation of each app installed
-- automatically, over the whole of it, in one statement, so an
-- organization never exists without them (ADR-0192 decision 4). An
-- installation's GRN is built from the organization's:
-- grn:<org id>/iam/installation/<slug>. A new organization's tasks are
-- marked moved: it has none kept where tasks were before (ADR-0467
-- decision 18). No trigger writes the mark, so that a server rolled
-- back to before the move marks nothing it could not serve.
-- name: CreateOrg :exec
WITH created AS (
    INSERT INTO orgs (grn, name, created_at, updated_at)
    VALUES (sqlc.arg('grn'), sqlc.arg('name'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
    RETURNING grn
), moved AS (
    INSERT INTO task_moving (org_grn, moved_at)
    SELECT grn, sqlc.arg('created_at') FROM created
)
INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
SELECT 'grn:' || grn_id(created.grn) || '/iam/installation/' || a.slug, created.grn, a.grn,
       'organization', a.grn, sqlc.arg('created_at')
FROM created, apps AS a
WHERE a.automatic_install;

-- name: GetOrg :one
SELECT * FROM orgs WHERE grn = $1;

-- name: ListOrgs :many
SELECT * FROM orgs
WHERE grn > sqlc.arg('after_grn')
ORDER BY grn
LIMIT sqlc.narg('row_limit');

-- name: UpdateOrg :one
UPDATE orgs SET
    name       = coalesce(sqlc.narg('name'), name),
    cowork_default_role = coalesce(sqlc.narg('cowork_default_role'), cowork_default_role),
    errands    = coalesce(sqlc.narg('errands'), errands),
    bot_internet = coalesce(sqlc.narg('bot_internet'), bot_internet),
    bot_hosts  = coalesce(sqlc.narg('bot_hosts')::text[], bot_hosts),
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: GetOrgBotReachForWrite :one
SELECT bot_internet, bot_hosts FROM orgs WHERE grn = $1 FOR NO KEY UPDATE;

-- name: RecordBotReachChange :exec
INSERT INTO org_changes (org_grn, event, kind, item, before, after, actor_kind, actor_grn)
VALUES (sqlc.arg('org_grn')::text, 'bot_reach_changed', 'organization', sqlc.arg('org_grn')::text,
    jsonb_build_object('botInternet', sqlc.arg('was_internet')::text, 'botHosts', sqlc.arg('was_hosts')::text[]),
    jsonb_build_object('botInternet', sqlc.arg('bot_internet')::text, 'botHosts', sqlc.arg('bot_hosts')::text[]),
    'person', sqlc.arg('actor_grn')::text);

-- name: DeleteOrg :execrows
DELETE FROM orgs WHERE grn = $1;

-- name: NameDeletion :exec
-- Names the organization this transaction deletes, which the trigger
-- orgs_begun asks for.
SELECT set_config('garam.org_deletion', sqlc.arg('org')::text, true);

-- name: HoldOrg :execrows
-- Held while a deletion begins, so whoever joins meanwhile is either
-- among the members it reads or refused by migration 000216's trigger.
SELECT 1 FROM orgs WHERE grn = $1 FOR UPDATE;

-- name: OrgMemberGRNs :many
SELECT user_grn FROM org_members WHERE org_grn = $1 ORDER BY user_grn;

-- name: InstalledElsewhere :many
SELECT a.grn AS app_grn, a.name, n.org_grn,
       (SELECT count(*) FROM running_declarations d JOIN instances i ON i.grn = d.instance_grn
        WHERE i.installation_grn = n.grn AND d.kind = 'Bot')::int AS bots
FROM apps a JOIN installations n ON n.app_grn = a.grn
WHERE a.org_grn = @org_grn::text AND n.org_grn <> a.org_grn
ORDER BY a.name, a.grn, n.org_grn;

-- name: RenewDeletion :execrows
UPDATE org_deletions SET expires_at = greatest(expires_at, now() + make_interval(secs => @lasts_seconds::float8))
WHERE org_grn = @org_grn AND confirmation = @confirmation AND expires_at > now();

-- name: BeginDeletion :exec
INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at)
VALUES (@org_grn, @confirmation, @member_grns, now() + make_interval(secs => @lasts_seconds::float8))
ON CONFLICT (org_grn) DO UPDATE
SET confirmation = EXCLUDED.confirmation, member_grns = EXCLUDED.member_grns, expires_at = EXCLUDED.expires_at
WHERE org_deletions.erasing_at IS NULL;

-- name: BeginErasing :execrows
-- From here the deletion lapses no more: its date is set past any that is
-- asked of it, which is what migration 000216's triggers read.
UPDATE org_deletions SET erasing_at = now(), erasing_by = @erasing_by::text, expires_at = now() + interval '100 years'
WHERE org_grn = @org_grn AND erasing_at IS NULL AND expires_at > now();

-- name: HoldErasing :exec
-- A release before this one sets the date of any deletion it is asked,
-- also of one being erased, so the date is set again.
UPDATE org_deletions SET expires_at = now() + interval '100 years'
WHERE org_grn = @org_grn AND erasing_at IS NOT NULL;

-- name: ErasingSince :one
SELECT (SELECT erasing_at FROM org_deletions WHERE org_grn = $1)::timestamptz AS since;

-- name: Erasing :one
SELECT EXISTS (SELECT 1 FROM org_deletions WHERE org_grn = $1 AND erasing_at IS NOT NULL) AS erasing;

-- name: ErasingOrgs :many
SELECT org_grn, erasing_by::text AS erasing_by, erasing_at::timestamptz AS erasing_at FROM org_deletions WHERE erasing_at IS NOT NULL ORDER BY erasing_at, org_grn;

-- name: DeletionStands :one
-- Whether a deletion that has not lapsed is of who is a member now. One
-- being erased stands whoever is a member: nothing takes it back.
SELECT EXISTS (
    SELECT 1 FROM org_deletions d
    WHERE d.org_grn = $1 AND (d.erasing_at IS NOT NULL OR d.expires_at > now()
      AND NOT EXISTS (SELECT 1 FROM org_members m
                      WHERE m.org_grn = d.org_grn AND m.user_grn <> ALL (d.member_grns)))
) AS stands;

-- name: CountOrgContents :one
-- What this organization holds of what DeleteOrg's cascade removes,
-- counted in one round trip so the numbers describe one moment.
-- Each count is of the rows keyed on the organization itself; the rows
-- keyed on those in turn -- group_members, project_members -- go with
-- their parent and are not counted separately.
SELECT
    (SELECT count(*) FROM groups      g WHERE g.org_grn = $1) AS group_count,
    (SELECT count(*) FROM projects    p WHERE p.org_grn = $1) AS project_count,
    (SELECT count(*) FROM org_members m WHERE m.org_grn = $1) AS member_count,
    (SELECT count(*) FROM invitations i WHERE i.org_grn = $1) AS invitation_count,
    (SELECT count(*) FROM cowork_nodes n WHERE n.org_grn = $1 AND n.kind IN ('page', 'canvas')) AS document_count,
    (SELECT count(*) FROM cowork_nodes n WHERE n.org_grn = $1 AND n.kind = 'file') AS file_count,
    (SELECT count(*) FROM installations i WHERE i.org_grn = $1) AS installation_count,
    (SELECT count(*) FROM instances i WHERE i.org_grn = $1) AS instance_count;

-- name: CreateGroup :exec
INSERT INTO groups (grn, org_grn, parent_grn, name, roles, policies, created_at, updated_at)
VALUES (@grn, @org_grn, sqlc.narg('parent_grn'), @name, @roles, @policies, @created_at, @updated_at);

-- name: GroupPlace :one
-- What says whether the group may stand under the parent (ADR-0394
-- decision 15): the level the parent stands at, 0 where the organization
-- has no such group; how many levels the group and what hangs under it
-- take, 0 where it is not made yet; and whether the parent is the group
-- itself or beneath it. It is read under LockPages, which every write
-- that changes the tree holds.
WITH RECURSIVE above AS (
    SELECT g.grn, g.org_grn, g.parent_grn, 1 AS level FROM groups g
    WHERE g.org_grn = @org_grn AND g.grn = @parent_grn::text
    UNION ALL
    SELECT g.grn, g.org_grn, g.parent_grn, a.level + 1 FROM above a
        JOIN groups g ON g.org_grn = a.org_grn AND g.grn = a.parent_grn
), beneath AS (
    SELECT g.grn, g.org_grn, 1 AS level FROM groups g
    WHERE g.org_grn = @org_grn AND g.grn = @grn::text
    UNION ALL
    SELECT g.grn, g.org_grn, b.level + 1 FROM beneath b
        JOIN groups g ON g.org_grn = b.org_grn AND g.parent_grn = b.grn
)
SELECT (SELECT count(*) FROM above)::int AS parent_level,
       (SELECT COALESCE(max(level), 0) FROM beneath)::int AS height,
       EXISTS (SELECT 1 FROM above WHERE above.grn = @grn::text) AS parent_beneath;

-- name: MoveGroup :one
-- One row: everything beneath the group names the team above it alone.
UPDATE groups SET parent_grn = sqlc.narg('parent_grn'), updated_at = @updated_at WHERE grn = @grn
RETURNING *;

-- name: LiftGroupsBeneath :exec
-- The groups directly beneath the group go to where it stands, before it
-- is deleted.
UPDATE groups c SET parent_grn = g.parent_grn, updated_at = @updated_at
FROM groups g
WHERE g.grn = @grn AND c.org_grn = g.org_grn AND c.parent_grn = g.grn;

-- name: GroupsAbove :many
-- Every group above each of those named, the nearest first.
WITH RECURSIVE above AS (
    SELECT g.grn AS of_grn, g.org_grn, g.parent_grn, 0 AS steps FROM groups g WHERE g.grn = ANY(@grns::text[])
    UNION ALL
    SELECT a.of_grn, g.org_grn, g.parent_grn, a.steps + 1 FROM above a
        JOIN groups g ON g.org_grn = a.org_grn AND g.grn = a.parent_grn
)
SELECT a.of_grn, g.grn, g.name FROM above a
    JOIN groups g ON g.org_grn = a.org_grn AND g.grn = a.parent_grn
ORDER BY a.of_grn, a.steps;

-- name: GroupsNear :many
-- The groups directly above, beneath and beside each of those named, by
-- name in each. Groups at the top stand beside one another.
SELECT o.grn AS of_grn, n.grn, n.name,
       (CASE WHEN n.grn = o.parent_grn THEN 'above' WHEN n.parent_grn = o.grn THEN 'beneath' ELSE 'beside' END)::text AS side
FROM groups o JOIN groups n ON n.org_grn = o.org_grn AND n.grn <> o.grn
    AND (n.grn = o.parent_grn OR n.parent_grn = o.grn OR n.parent_grn IS NOT DISTINCT FROM o.parent_grn)
WHERE o.grn = ANY(@grns::text[])
ORDER BY o.grn, n.name, n.grn;

-- name: GetGroup :one
SELECT * FROM groups WHERE grn = $1;

-- name: ListGroups :many
SELECT * FROM groups
WHERE org_grn = sqlc.arg('org_grn') AND grn > sqlc.arg('after_grn')
ORDER BY grn
LIMIT sqlc.narg('row_limit');

-- SearchGroups answers the org's groups whose name matches pattern or
-- whose GRN matches id_pattern, case aside, ordered by GRN. id_pattern
-- is a LIKE pattern over the whole GRN that lib/grn builds.
-- name: SearchGroups :many
SELECT * FROM groups
WHERE org_grn = sqlc.arg('org_grn')
  AND (name ILIKE sqlc.arg('pattern') OR grn ILIKE sqlc.arg('id_pattern'))
ORDER BY grn;

-- name: SetGroupContact :exec
UPDATE groups SET contact_grn = sqlc.narg('contact_grn'), updated_at = @updated_at WHERE grn = @grn;

-- name: TeamContactReceives :one
SELECT team_contact_receives(@group_grn::text, @contact_grn::text)::boolean;

-- name: SetGroupIntro :exec
INSERT INTO contact_intros (org_grn, entry_grn, about, written_by, written_at)
SELECT g.org_grn, g.grn, @about, @written_by, @written_at FROM groups g WHERE g.grn = @grn
ON CONFLICT (org_grn, entry_grn) DO UPDATE SET
    about = EXCLUDED.about, written_by = EXCLUDED.written_by, written_at = EXCLUDED.written_at;

-- name: DeleteGroupIntro :exec
DELETE FROM contact_intros i USING groups g
WHERE g.grn = @grn AND i.org_grn = g.org_grn AND i.entry_grn = g.grn;

-- name: ListGroupFaces :many
-- What each group's introduction says and whom it names as its contact,
-- with that one's stored name and whether they receive now.
SELECT g.grn, coalesce(i.about, '')::text AS about, coalesce(g.contact_grn, '')::text AS contact_grn,
       coalesce(u.nickname, '')::text AS person_name,
       coalesce(b.name, p.name, '')::text AS bot_name,
       (g.contact_grn IS NOT NULL AND team_contact_receives(g.grn, g.contact_grn))::boolean AS receives
FROM groups g
    LEFT JOIN contact_intros i ON i.org_grn = g.org_grn AND i.entry_grn = g.grn
    LEFT JOIN org_members m ON m.org_grn = g.org_grn AND m.user_grn = g.contact_grn
    LEFT JOIN users u ON u.grn = m.user_grn
    LEFT JOIN registered_bots b ON b.org_grn = g.org_grn AND b.state = 'active' AND b.seat_grn = g.contact_grn
    LEFT JOIN placed_bots p ON p.org_grn = g.org_grn AND p.grn = g.contact_grn AND p.id = grn_id(g.contact_grn)
WHERE g.grn = ANY(@grns::text[]) AND (i.about IS NOT NULL OR g.contact_grn IS NOT NULL);

-- name: UpdateGroup :one
UPDATE groups SET
    name       = coalesce(sqlc.narg('name'), name),
    roles      = coalesce(sqlc.narg('roles')::text[], roles),
    policies   = coalesce(sqlc.narg('policies')::text[], policies),
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: LockPages :exec
-- Takes the lock under which an organization's pages move, are
-- restricted and are listed, so a person who leaves the organization, a
-- list that changes and a team deleted together see one another's
-- managers. A transaction takes it before any row: a list that changes
-- holds it while it marks the people, bots and teams on the list for the
-- policy feed, so one that had marked them first and then asked for the
-- lock would wait for it in a circle.
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

-- name: LockPageRows :exec
-- Every page of the organization, before the organization's own row: a
-- write that updates one page twice asks for its organization's row at
-- the second update, so a deletion that held that row while its cascade
-- waited for the page would wait in a circle. The less deep come first
-- and then by ID, the order every transaction locks pages in, and
-- LockPages holds the depths still.
WITH RECURSIVE deep AS (
    SELECT c.id, 0 AS depth FROM cowork_nodes c WHERE c.org_grn = @org_grn::text AND c.parent_id IS NULL
    UNION ALL
    SELECT c.id, d.depth + 1 FROM deep d JOIN cowork_nodes c ON c.parent_id = d.id
)
SELECT 1 FROM cowork_nodes n JOIN deep d ON d.id = n.id ORDER BY d.depth, n.id FOR UPDATE OF n;

-- name: UnmanagedPages :many
-- The pages of the group's organization that are shared only to those
-- listed and that nobody manages (cowork.no_manager).
SELECT n.id FROM cowork_nodes n JOIN groups g ON g.org_grn = n.org_grn
WHERE g.grn = @group_grn::text AND n.listed_only AND NOT EXISTS (SELECT 1 FROM cowork_managers(n.id))
ORDER BY n.id;

-- name: GroupAloneIsListed :one
-- Whether a page shared only to those listed has the group on its list
-- with manage and no member of the organization otherwise, whatever the
-- lists above it hold them to: the group's line is then all that says who
-- the page is for.
SELECT EXISTS (
    SELECT 1 FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
    WHERE s.recipient_grn = @group_grn::text AND s.role = 'manage' AND n.listed_only
      AND NOT EXISTS (
          SELECT 1 FROM cowork_shares o
              LEFT JOIN group_members g ON g.group_grn = o.recipient_grn
              JOIN org_members m ON m.org_grn = n.org_grn AND m.user_grn IN (o.recipient_grn, g.member_grn)
          WHERE o.node_id = n.id AND o.role = 'manage' AND o.recipient_grn <> s.recipient_grn));

-- name: DeleteGroupShares :exec
DELETE FROM cowork_shares WHERE recipient_grn = @group_grn::text;

-- name: UnansweredTeamMail :many
SELECT id, org_grn FROM team_mail WHERE team_grn = @grn AND direction = 'in' AND answered_at IS NULL
ORDER BY created_at, id;

-- name: AnswerTeamMail :exec
-- garam answers a piece of the group's mail that nobody did, before the
-- group is deleted: nobody is left to (ADR-0394 decision 9).
INSERT INTO team_mail (id, org_grn, team_grn, team_name, direction, by_garam, for_grn, body, body_sealed, key_version, in_reply_to)
SELECT @id, m.org_grn, m.team_grn, g.name, 'out', true, m.writer_grn, @body, @body_sealed, @key_version, m.id
FROM team_mail m JOIN groups g ON g.grn = m.team_grn
WHERE m.id = @piece;

-- name: DeleteTeamMail :exec
-- What was answered stays with whom it was for.
DELETE FROM team_mail WHERE team_grn = @grn AND direction = 'in';

-- name: DeleteGroup :execrows
DELETE FROM groups WHERE grn = $1;

-- name: AddGroupMember :execrows
-- A registered bot joins only while its registration with the group's
-- organization is active (ADR-0309): no row is written otherwise.
INSERT INTO group_members (group_grn, member_grn)
SELECT sqlc.arg('group_grn'), sqlc.arg('member_grn')
WHERE NOT EXISTS (
    SELECT 1 FROM registered_bots b
    WHERE b.grn = sqlc.arg('member_grn')
      AND (b.state <> 'active'
           OR b.org_grn IS DISTINCT FROM (SELECT g.org_grn FROM groups g WHERE g.grn = sqlc.arg('group_grn')))
);

-- name: RemoveGroupMember :execrows
DELETE FROM group_members WHERE group_grn = $1 AND member_grn = $2;

-- name: ListGroupMembers :many
SELECT member_grn FROM group_members WHERE group_grn = $1 ORDER BY member_grn;

-- ListMemberGroups pages the org's Groups the member belongs to, in
-- the order ListGroups pages them all.
-- name: ListMemberGroups :many
SELECT g.* FROM groups g
JOIN group_members m ON m.group_grn = g.grn
WHERE g.org_grn = sqlc.arg('org_grn') AND m.member_grn = sqlc.arg('member_grn')
  AND g.grn > sqlc.arg('after_grn')
ORDER BY g.grn
LIMIT sqlc.narg('row_limit');

-- PutGroupGrant gives the group a role on the resource, or replaces the
-- one it holds there (ADR-0363). The resource is the group's
-- organization or a project of it; any other writes no row.
-- name: PutGroupGrant :execrows
INSERT INTO group_grants (group_grn, resource_grn, project_grn, role, granted_by, granted_at)
SELECT g.grn, sqlc.arg('resource_grn'), p.grn, sqlc.arg('role'), sqlc.arg('granted_by'), sqlc.arg('granted_at')
FROM groups g
    LEFT JOIN projects p ON p.grn = sqlc.arg('resource_grn') AND p.org_grn = g.org_grn
WHERE g.grn = sqlc.arg('group_grn')
  AND (g.org_grn = sqlc.arg('resource_grn') OR p.grn IS NOT NULL)
ON CONFLICT (group_grn, resource_grn) DO UPDATE SET
    role       = EXCLUDED.role,
    granted_by = EXCLUDED.granted_by,
    granted_at = EXCLUDED.granted_at;

-- name: DeleteGroupGrant :execrows
DELETE FROM group_grants WHERE group_grn = $1 AND resource_grn = $2;

-- ListGroupGrants answers the grants of the groups named, with the name
-- of the organization or project each is on.
-- name: ListGroupGrants :many
SELECT gg.group_grn, gg.resource_grn, gg.role, gg.granted_by, gg.granted_at,
       coalesce(p.name, o.name)::text AS resource_name
FROM group_grants gg
    LEFT JOIN projects p ON p.grn = gg.project_grn
    LEFT JOIN orgs o ON o.grn = gg.resource_grn
WHERE gg.group_grn = ANY (sqlc.arg('group_grns')::text[])
ORDER BY gg.group_grn, gg.resource_grn;

-- ListMemberAccess answers every role the member holds in the
-- organization and where it comes from: the membership's own role,
-- each grant of a group it is in, each such group's own roles, and
-- each project's own roles. A registered bot's entry from a group or a
-- project is held only while its owner is in it, as policy_entity_state
-- feeds it (ADR-0363).
-- name: ListMemberAccess :many
WITH bot AS (
    SELECT r.owner_grn FROM registered_bots r
    WHERE r.grn = sqlc.arg('member_grn') AND r.org_grn = sqlc.arg('org_grn')
), suspended AS (
    SELECT principal_suspended(sqlc.arg('org_grn'), sqlc.arg('member_grn')) AS now
), in_group AS (
    SELECT g.grn, g.name, g.roles,
           CASE
               WHEN (SELECT now FROM suspended) THEN 'suspended'
               WHEN NOT EXISTS (SELECT 1 FROM bot) THEN 'held'
               WHEN NOT EXISTS (
                   SELECT 1 FROM group_members o
                   WHERE o.group_grn = g.grn AND o.member_grn = (SELECT owner_grn FROM bot))
                   THEN 'owner_not_in_team'
               ELSE 'held'
           END AS standing
    FROM groups g JOIN group_members m ON m.group_grn = g.grn
    WHERE g.org_grn = sqlc.arg('org_grn') AND m.member_grn = sqlc.arg('member_grn')
)
SELECT o.grn::text AS resource_grn, o.name::text AS resource_name, m.role::text AS role,
       'membership'::text AS source_kind, o.grn::text AS source_grn, o.name::text AS source_name,
       CASE WHEN (SELECT now FROM suspended) THEN 'suspended' ELSE 'held' END::text AS standing
FROM org_members m JOIN orgs o ON o.grn = m.org_grn
WHERE m.org_grn = sqlc.arg('org_grn') AND m.user_grn = sqlc.arg('member_grn')
UNION ALL
SELECT gg.resource_grn, coalesce(p.name, o.name), gg.role,
       'group', ig.grn, ig.name, ig.standing
FROM in_group ig
    JOIN group_grants gg ON gg.group_grn = ig.grn
    LEFT JOIN projects p ON p.grn = gg.project_grn
    LEFT JOIN orgs o ON o.grn = gg.resource_grn
UNION ALL
SELECT ig.grn, ig.name, r.role, 'group', ig.grn, ig.name, ig.standing
FROM in_group ig, unnest(ig.roles) AS r(role)
UNION ALL
SELECT p.grn, p.name, r.role, 'project', p.grn, p.name,
       CASE
           WHEN (SELECT now FROM suspended) THEN 'suspended'
           WHEN NOT EXISTS (SELECT 1 FROM bot) THEN 'held'
           WHEN NOT EXISTS (
               SELECT 1 FROM project_members o
               WHERE o.project_grn = p.grn AND o.member_grn = (SELECT owner_grn FROM bot))
               THEN 'owner_not_in_project'
           ELSE 'held'
       END
FROM projects p JOIN project_members m ON m.project_grn = p.grn,
     unnest(p.roles) AS r(role)
WHERE p.org_grn = sqlc.arg('org_grn') AND m.member_grn = sqlc.arg('member_grn')
ORDER BY 1, 5, 3;

-- name: CreateProject :exec
INSERT INTO projects (grn, org_grn, name, roles, policies, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetProject :one
SELECT * FROM projects WHERE grn = $1;

-- name: ListProjects :many
SELECT * FROM projects
WHERE org_grn = sqlc.arg('org_grn') AND grn > sqlc.arg('after_grn')
ORDER BY grn
LIMIT sqlc.narg('row_limit');

-- SearchProjects answers the org's projects as SearchGroups answers
-- its groups.
-- name: SearchProjects :many
SELECT * FROM projects
WHERE org_grn = sqlc.arg('org_grn')
  AND (name ILIKE sqlc.arg('pattern') OR grn ILIKE sqlc.arg('id_pattern'))
ORDER BY grn;

-- name: UpdateProject :one
UPDATE projects SET
    name       = coalesce(sqlc.narg('name'), name),
    roles      = coalesce(sqlc.narg('roles')::text[], roles),
    policies   = coalesce(sqlc.narg('policies')::text[], policies),
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: DeleteProject :execrows
DELETE FROM projects WHERE grn = $1;

-- name: AddProjectMember :execrows
-- As AddGroupMember: a registered bot joins only while its
-- registration with the project's organization is active.
INSERT INTO project_members (project_grn, member_grn)
SELECT sqlc.arg('project_grn'), sqlc.arg('member_grn')
WHERE NOT EXISTS (
    SELECT 1 FROM registered_bots b
    WHERE b.grn = sqlc.arg('member_grn')
      AND (b.state <> 'active'
           OR b.org_grn IS DISTINCT FROM (SELECT p.org_grn FROM projects p WHERE p.grn = sqlc.arg('project_grn')))
);

-- name: RemoveProjectMember :execrows
DELETE FROM project_members WHERE project_grn = $1 AND member_grn = $2;

-- name: ListProjectMembers :many
SELECT member_grn FROM project_members WHERE project_grn = $1 ORDER BY member_grn;

-- name: AddOrgMember :exec
INSERT INTO org_members (org_grn, user_grn, role, created_at)
VALUES ($1, $2, $3, $4);

-- name: GetOrgMember :one
SELECT * FROM org_members WHERE org_grn = $1 AND user_grn = $2;

-- name: ListOrgMembers :many
SELECT * FROM org_members WHERE org_grn = $1 ORDER BY user_grn;

-- name: RemoveOrgMember :execrows
DELETE FROM org_members WHERE org_grn = $1 AND user_grn = $2;

-- name: SetOrgMemberRole :one
UPDATE org_members SET role = $3 WHERE org_grn = $1 AND user_grn = $2 RETURNING *;

-- A suspension the member's own request to delete their account made
-- becomes an administrator's, which keeping the account does not end
-- (garam ADR-0420 decision 7).
-- name: SuspendOrgMember :one
UPDATE org_members SET suspended_by_deletion = false,
    suspended_at = CASE WHEN suspended_by_deletion THEN sqlc.arg('at') ELSE COALESCE(suspended_at, sqlc.arg('at')) END
WHERE org_grn = sqlc.arg('org_grn') AND user_grn = sqlc.arg('user_grn') RETURNING *;

-- name: MemberIsClosing :one
SELECT EXISTS (SELECT 1 FROM users WHERE grn = @user_grn AND deletion_requested_at IS NOT NULL);

-- name: ResumeOrgMember :one
UPDATE org_members SET suspended_at = NULL
WHERE org_grn = sqlc.arg('org_grn') AND user_grn = sqlc.arg('user_grn') RETURNING *;

-- name: CountOtherActiveOwners :one
SELECT count(*)::int FROM org_members
WHERE org_grn = sqlc.arg('org_grn') AND role = 'owner' AND suspended_at IS NULL
  AND user_grn <> sqlc.arg('user_grn');

-- name: ListInviters :many
-- Who issued the invitation each member of the org joined by: the
-- latest accepted one, for a user who accepted more than one. One user
-- when user_grn is given, every one when it is not.
SELECT DISTINCT ON (accepted_by) accepted_by, created_by FROM invitations
WHERE org_grn = sqlc.arg('org_grn') AND accepted_by IS NOT NULL
  AND (sqlc.narg('user_grn')::text IS NULL OR accepted_by = sqlc.narg('user_grn'))
ORDER BY accepted_by, accepted_at DESC;

-- name: RemoveGroupMembershipsInOrg :exec
DELETE FROM group_members
WHERE member_grn = sqlc.arg('member_grn')
  AND group_grn IN (SELECT grn FROM groups WHERE org_grn = sqlc.arg('org_grn'));

-- name: RemoveProjectMembershipsInOrg :exec
DELETE FROM project_members
WHERE member_grn = sqlc.arg('member_grn')
  AND project_grn IN (SELECT grn FROM projects WHERE org_grn = sqlc.arg('org_grn'));

-- name: ListOrgsByMember :many
SELECT o.* FROM orgs o
JOIN org_members m ON m.org_grn = o.grn
WHERE m.user_grn = sqlc.arg('user_grn') AND o.grn > sqlc.arg('after_grn')
ORDER BY o.grn
LIMIT sqlc.narg('row_limit');

-- name: ListRolesByMember :many
SELECT org_grn, role FROM org_members
WHERE user_grn = sqlc.arg('user_grn') AND org_grn = ANY(sqlc.arg('org_grns')::text[]);

-- name: ListActiveOrgsByMember :many
SELECT o.* FROM orgs o
JOIN org_members m ON m.org_grn = o.grn
WHERE m.user_grn = sqlc.arg('user_grn') AND m.suspended_at IS NULL
ORDER BY o.grn;

-- name: CreateInvitation :exec
WITH pruned AS (
    DELETE FROM invitations WHERE expires_at <= now() AND accepted_at IS NULL
)
INSERT INTO invitations (id, token_hash, org_grn, role, created_by, created_at, expires_at, email_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetInvitation :one
SELECT * FROM invitations WHERE token_hash = $1;

-- name: ListPendingInvitations :many
SELECT * FROM invitations
WHERE org_grn = sqlc.arg('org_grn') AND accepted_at IS NULL AND expires_at > now()
  AND (sqlc.narg('after_at')::timestamptz IS NULL OR created_at < sqlc.narg('after_at')::timestamptz
       OR (created_at = sqlc.narg('after_at')::timestamptz AND id > sqlc.arg('after_id')::uuid))
ORDER BY created_at DESC, id
LIMIT sqlc.narg('row_limit');

-- Matches only an unspent invitation, and a row an accept or a claim
-- holds is waited on, so a revocation and a spending never both take
-- effect (ADR-0136).
-- name: RevokeInvitation :execrows
DELETE FROM invitations
WHERE org_grn = sqlc.arg('org_grn') AND id = sqlc.arg('id') AND accepted_at IS NULL;

-- name: InvitationExists :one
SELECT EXISTS (
    SELECT 1 FROM invitations WHERE org_grn = sqlc.arg('org_grn') AND id = sqlc.arg('id')
);

-- name: AcceptInvitation :one
UPDATE invitations SET accepted_by = $2, accepted_at = $3
WHERE token_hash = $1 AND accepted_at IS NULL AND expires_at > $3
RETURNING *;

-- A claimed invitation has accepted_at set and accepted_by NULL: a
-- registration holds it while the account it is for does not exist
-- yet, since accepted_by references users. Every read takes it as
-- spent. A registration that crashed while holding it leaves it so,
-- which fails closed: an admin issues a new invitation (#1381).
-- name: ClaimInvitation :one
UPDATE invitations SET accepted_at = sqlc.arg('claimed_at')
WHERE token_hash = sqlc.arg('token_hash') AND accepted_at IS NULL
  AND expires_at > sqlc.arg('claimed_at')
RETURNING *;

-- Matches only the claim taken at claimed_at, so it completes no
-- other holder's claim.
-- name: CompleteInvitationClaim :execrows
UPDATE invitations SET accepted_by = sqlc.arg('accepted_by')
WHERE token_hash = sqlc.arg('token_hash') AND accepted_by IS NULL
  AND accepted_at = sqlc.arg('claimed_at');

-- The addresses a user's ways to sign in verified, as hashes (ADR-0359).
-- One Apple gave is nobody's mailbox to invite.
-- name: SignInAddresses :many
SELECT address_hash::bytea AS address_hash FROM user_sign_ins
WHERE user_grn = $1 AND address_hash IS NOT NULL AND NOT address_relayed;

-- Matches only the claim taken at claimed_at, so it undoes no other
-- holder's claim and never an accepted invitation.
-- name: ReleaseInvitationClaim :execrows
UPDATE invitations SET accepted_at = NULL
WHERE token_hash = sqlc.arg('token_hash') AND accepted_by IS NULL
  AND accepted_at = sqlc.arg('claimed_at');

-- What an organization's own file has of it, a page at a time: each row
-- as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).
-- name: ExportOrg :one
SELECT json_strip_nulls(json_build_object('id', grn, 'name', name, 'createdAt', created_at, 'updatedAt', updated_at,
    'ordersPerMonth', orders_per_month, 'ordersPerPersonDay', orders_per_person_day, 'botHoursPerMonth', bot_hours_per_month,
    'documentsDefaultRole', cowork_default_role, 'errands', errands, 'botInternet', bot_internet, 'botHosts', bot_hosts,
    'botWorkStopped', bot_work_stopped, 'botWorkChangedBy', bot_work_changed_by, 'botWorkChangedAt', bot_work_changed_at,
    'botWork', (SELECT json_agg(json_strip_nulls(json_build_object('bot', s.bot_grn, 'on', s.switched_on,
            'changedBy', s.changed_by, 'changedAt', s.changed_at)) ORDER BY s.bot_grn)
        FROM bot_work_settings s WHERE s.org_grn = @org_grn))) AS value
FROM orgs WHERE grn = @org_grn;

-- name: ExportMembers :many
SELECT m.user_grn AS key, json_strip_nulls(json_build_object('id', m.user_grn, 'name', u.nickname, 'role', m.role,
    'joinedAt', m.created_at, 'suspendedAt', m.suspended_at)) AS value
FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn > @after::text
ORDER BY m.user_grn LIMIT @most;

-- name: ExportGroups :many
SELECT g.grn AS key, json_strip_nulls(json_build_object('id', g.grn, 'name', g.name, 'parent', g.parent_grn, 'contact', g.contact_grn,
    'roles', g.roles, 'policies', g.policies, 'createdAt', g.created_at, 'updatedAt', g.updated_at,
    'members', (SELECT coalesce(json_agg(json_build_object('id', m.member_grn, 'joinedAt', m.joined_at) ORDER BY m.member_grn), '[]')
        FROM group_members m WHERE m.group_grn = g.grn),
    'grants', (SELECT coalesce(json_agg(json_build_object('on', a.resource_grn, 'role', a.role, 'grantedBy', a.granted_by,
        'grantedAt', a.granted_at) ORDER BY a.resource_grn), '[]')
        FROM group_grants a WHERE a.group_grn = g.grn))) AS value
FROM groups g
WHERE g.org_grn = @org_grn AND g.grn > @after::text
ORDER BY g.grn LIMIT @most;

-- name: ExportProjects :many
SELECT p.grn AS key, json_build_object('id', p.grn, 'name', p.name, 'roles', p.roles, 'policies', p.policies,
    'createdAt', p.created_at, 'updatedAt', p.updated_at,
    'members', ARRAY(SELECT m.member_grn FROM project_members m WHERE m.project_grn = p.grn ORDER BY m.member_grn)) AS value
FROM projects p
WHERE p.org_grn = @org_grn AND p.grn > @after::text
ORDER BY p.grn LIMIT @most;
