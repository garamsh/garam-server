-- Writes the organization, an installation of each app installed
-- automatically, over the whole of it, and one instance of each
-- app that holds a single instance and is the platform's default
-- cluster, in one statement, so an organization never exists without
-- them (ADR-0192 decision 4, ADR-0246 decision 1). The default
-- cluster's app is installed only where default_cluster is set, so a
-- deployment that has it off writes neither its installation nor its
-- instance (ADR-0325 decision 1). An installation's GRN is built from
-- the organization's: grn:<org id>/iam/installation/<slug>.
-- name: CreateOrg :exec
WITH created AS (
    INSERT INTO orgs (grn, name, created_at, updated_at)
    VALUES (sqlc.arg('grn'), sqlc.arg('name'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
    RETURNING grn
), installed AS (
    INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
    SELECT 'grn:' || grn_id(created.grn) || '/iam/installation/' || a.slug, created.grn, a.grn,
           'organization', a.grn, sqlc.arg('created_at')
    FROM created, apps AS a
    WHERE a.automatic_install
      AND (a.grn <> 'grn:root/iam/app/garam-default-cluster' OR sqlc.arg('default_cluster')::boolean)
    RETURNING grn, org_grn, app_grn, created_by
)
INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, description, kind)
SELECT 'grn:' || grn_id(installed.org_grn) || '/iam/instance/'
           || substr(replace(gen_random_uuid()::text, '-', ''), 1, 16),
       installed.org_grn, installed.grn, installed.created_by, sqlc.arg('created_at'),
       'default cluster', 'The bot cluster garam runs for every organization.', ''
FROM installed
WHERE installed.app_grn = 'grn:root/iam/app/garam-default-cluster';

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
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

-- name: DeleteOrg :execrows
DELETE FROM orgs WHERE grn = $1;

-- name: CountOrgContents :one
-- What this organization holds of what DeleteOrg's cascade removes,
-- counted in one round trip so the four numbers describe one moment.
-- Each count is of the rows keyed on the organization itself; the rows
-- keyed on those in turn -- group_members, project_members -- go with
-- their parent and are not counted separately.
SELECT
    (SELECT count(*) FROM groups      g WHERE g.org_grn = $1) AS group_count,
    (SELECT count(*) FROM projects    p WHERE p.org_grn = $1) AS project_count,
    (SELECT count(*) FROM org_members m WHERE m.org_grn = $1) AS member_count,
    (SELECT count(*) FROM invitations i WHERE i.org_grn = $1) AS invitation_count;

-- name: CreateGroup :exec
INSERT INTO groups (grn, org_grn, name, roles, policies, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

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

-- name: UpdateGroup :one
UPDATE groups SET
    name       = coalesce(sqlc.narg('name'), name),
    roles      = coalesce(sqlc.narg('roles')::text[], roles),
    policies   = coalesce(sqlc.narg('policies')::text[], policies),
    updated_at = sqlc.arg('updated_at')
WHERE grn = sqlc.arg('grn')
RETURNING *;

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

-- name: CreateInvitation :exec
WITH pruned AS (
    DELETE FROM invitations WHERE expires_at <= now() AND accepted_at IS NULL
)
INSERT INTO invitations (id, token, org_grn, role, created_by, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetInvitation :one
SELECT * FROM invitations WHERE token = $1;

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
WHERE token = $1 AND accepted_at IS NULL AND expires_at > $3
RETURNING *;

-- A claimed invitation has accepted_at set and accepted_by NULL: a
-- registration holds it while the account it is for does not exist
-- yet, since accepted_by references users. Every read takes it as
-- spent. A registration that crashed while holding it leaves it so,
-- which fails closed: an admin issues a new invitation (#1381).
-- name: ClaimInvitation :one
UPDATE invitations SET accepted_at = sqlc.arg('claimed_at')
WHERE token = sqlc.arg('token') AND accepted_at IS NULL
  AND expires_at > sqlc.arg('claimed_at')
RETURNING *;

-- Matches only the claim taken at claimed_at, so it completes no
-- other holder's claim.
-- name: CompleteInvitationClaim :execrows
UPDATE invitations SET accepted_by = sqlc.arg('accepted_by')
WHERE token = sqlc.arg('token') AND accepted_by IS NULL
  AND accepted_at = sqlc.arg('claimed_at');

-- Matches only the claim taken at claimed_at, so it undoes no other
-- holder's claim and never an accepted invitation.
-- name: ReleaseInvitationClaim :execrows
UPDATE invitations SET accepted_at = NULL
WHERE token = sqlc.arg('token') AND accepted_by IS NULL
  AND accepted_at = sqlc.arg('claimed_at');
