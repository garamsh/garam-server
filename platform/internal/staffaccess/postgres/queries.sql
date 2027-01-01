-- name: BeingDeleted :one
SELECT EXISTS (SELECT 1 FROM org_deletions d WHERE d.org_grn = @org_grn AND d.expires_at > now());

-- HoldOrg holds the organization, as every change of its members does
-- before it writes one.
-- name: HoldOrg :one
SELECT grn FROM orgs WHERE grn = @org_grn FOR KEY SHARE;

-- HoldOwner answers a row where who is an owner of the organization who
-- is not suspended, and holds them one until the transaction ends.
-- name: HoldOwner :one
SELECT role FROM org_members
WHERE org_grn = @org_grn AND user_grn = @user_grn AND role = 'owner' AND suspended_at IS NULL
FOR SHARE;

-- Insert makes a grant that ends its hours later, by the database's
-- clock.
-- name: Insert :one
INSERT INTO staff_grants (id, org_grn, allowed_by, started_at, ends_at, reason, key_version)
SELECT @id, @org_grn, @allowed_by, n.at, n.at + make_interval(hours => sqlc.arg('hours')::int), @reason, @key_version
FROM (SELECT clock_timestamp() AS at) n
RETURNING started_at, ends_at;

-- InsertScopes writes what a grant opens, of what the organization has,
-- and answers how many it wrote.
-- name: InsertScopes :execrows
INSERT INTO staff_grant_scopes (grant_id, thing_grn, opens)
SELECT @grant_id, s.thing, s.opens
FROM (SELECT unnest(@things::text[]) AS thing, unnest(@opens::text[]) AS opens) s
WHERE CASE WHEN s.opens = 'task' THEN EXISTS (
        SELECT 1 FROM tasks t WHERE t.org_grn = @org_grn AND t.id = grn_id(s.thing)::uuid)
    ELSE EXISTS (SELECT 1 FROM groups g WHERE g.org_grn = @org_grn AND g.grn = s.thing)
        OR EXISTS (SELECT 1 FROM projects p WHERE p.org_grn = @org_grn AND p.grn = s.thing) END;

-- Hold answers whether the grant is active, and holds it so until the
-- transaction ends.
-- name: Hold :one
SELECT (ended_at IS NULL AND ends_at > clock_timestamp())::boolean AS active FROM staff_grants
WHERE org_grn = @org_grn AND id = @id
FOR NO KEY UPDATE;

-- name: End :exec
UPDATE staff_grants SET ended_at = least(clock_timestamp(), ends_at), ended_by = @ended_by::text
WHERE org_grn = @org_grn AND id = @id AND ended_at IS NULL;

-- name: EndEvery :many
UPDATE staff_grants SET ended_at = least(clock_timestamp(), ends_at)
WHERE ended_at IS NULL AND ends_at > clock_timestamp()
RETURNING id, org_grn;

-- name: List :many
SELECT id, allowed_by, ended_by, started_at, ends_at, ended_at, reason, key_version,
    (ended_at IS NULL AND ends_at > clock_timestamp())::boolean AS active
FROM staff_grants
WHERE org_grn = @org_grn AND (sqlc.narg('before_at')::timestamptz IS NULL
    OR (started_at, id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY started_at DESC, id DESC LIMIT sqlc.narg('most')::int;

-- name: Scopes :many
SELECT grant_id, thing_grn, opens FROM staff_grant_scopes WHERE grant_id = ANY(@grant_ids::uuid[])
ORDER BY grant_id, thing_grn, opens;

-- TellCompany writes a row of the Inbox for every owner and
-- administrator who is not suspended, who did it among them.
-- name: TellCompany :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, company)
SELECT m.user_grn, m.org_grn, 'company', @link::text, 'company', @grant_id::uuid, @company::text
FROM org_members m
WHERE m.org_grn = @org_grn AND m.role IN ('owner', 'admin') AND m.suspended_at IS NULL;

-- name: ExportGrants :many
SELECT g.id, g.reason, g.key_version, json_strip_nulls(json_build_object('id', g.id,
    'allowedBy', json_build_object('grn', g.allowed_by, 'name', allower.nickname), 'startedAt', g.started_at, 'endsAt', g.ends_at,
    'endedAt', g.ended_at, 'endedBy', CASE WHEN g.ended_by IS NOT NULL THEN json_build_object('grn', g.ended_by, 'name', ender.nickname) END,
    'opens', (SELECT json_agg(json_build_object('grn', s.thing_grn, 'opens', s.opens) ORDER BY s.thing_grn, s.opens)
        FROM staff_grant_scopes s WHERE s.grant_id = g.id))) AS value
FROM staff_grants g
LEFT JOIN users allower ON allower.grn = g.allowed_by LEFT JOIN users ender ON ender.grn = g.ended_by
WHERE g.org_grn = @org_grn AND g.id > @after::uuid
ORDER BY g.id LIMIT @most;

-- ExportReads answers what garam's staff were answered, in the shape of
-- a line of the access log.
-- name: ExportReads :many
SELECT r.id::text AS key, json_strip_nulls(json_build_object('id', 'staff-' || r.id, 'at', r.at,
    'who', json_build_object('kind', 'staff', 'name', r.staff_name), 'kind', 'staff',
    'event', CASE WHEN r.listed IS NULL THEN 'staff.read' ELSE 'staff.listed' END,
    'item', json_build_object('grn', r.item_grn, 'kind', r.kind), 'count', r.listed, 'grant', r.grant_id, 'result', 'allowed')) AS value
FROM staff_reads r
WHERE r.org_grn = @org_grn AND r.id > coalesce(nullif(@after::text, ''), '0')::bigint
ORDER BY r.id LIMIT @most;

-- Opened answers what the grants of an organization open now. A team or
-- a project that was made after the grant is another one by its name.
-- name: Opened :many
SELECT g.id, g.ends_at, s.thing_grn, s.opens, coalesce(t.name, p.name, '')::text AS name
FROM staff_grants g JOIN staff_grant_scopes s ON s.grant_id = g.id
LEFT JOIN groups t ON t.grn = s.thing_grn AND t.org_grn = g.org_grn AND t.created_at <= g.started_at
LEFT JOIN projects p ON p.grn = s.thing_grn AND p.org_grn = g.org_grn AND p.created_at <= g.started_at
WHERE g.org_grn = @org_grn AND g.ended_at IS NULL AND g.ends_at > clock_timestamp()
  AND NOT EXISTS (SELECT 1 FROM org_deletions d WHERE d.org_grn = g.org_grn AND d.expires_at > now())
  AND (s.opens = 'task' OR t.grn IS NOT NULL OR p.grn IS NOT NULL)
ORDER BY g.started_at, g.id, s.thing_grn, s.opens;

-- Keep writes a line while its grant stands, which it holds as it is.
-- name: Keep :execrows
INSERT INTO staff_reads (org_grn, grant_id, staff_grn, staff_name, item_grn, kind, listed)
SELECT g.org_grn, g.id, @staff_grn, @staff_name, @item_grn, @kind, sqlc.narg('listed')::int
FROM staff_grants g
WHERE g.org_grn = @org_grn AND g.id = @grant_id AND g.ended_at IS NULL AND g.ends_at > clock_timestamp()
FOR SHARE OF g;

-- BotsOf answers the bots that stand in teams and projects, or only one,
-- by GRN. A registered one stands where its owner does too and is not
-- suspended, as the policy has it (policy_entity_state).
-- name: BotsOf :many
SELECT m.member_grn AS grn, m.of_grn, coalesce(r.name, p.name, b.name, '')::text AS name
FROM (SELECT g.member_grn, g.group_grn AS of_grn FROM group_members g WHERE g.group_grn = ANY(@things::text[])
      UNION ALL SELECT j.member_grn, j.project_grn FROM project_members j WHERE j.project_grn = ANY(@things::text[])) m
LEFT JOIN registered_bots r ON r.grn = m.member_grn AND r.org_grn = @org_grn::text AND r.state = 'active'
LEFT JOIN placed_bots p ON p.grn = m.member_grn AND p.org_grn = @org_grn::text
LEFT JOIN bots b ON b.grn = m.member_grn AND b.org_grn = @org_grn::text
WHERE m.member_grn > @after::text AND (@only::text = '' OR m.member_grn = @only)
  AND (p.grn IS NOT NULL OR b.grn IS NOT NULL
       OR r.grn IS NOT NULL AND NOT principal_suspended(@org_grn::text, r.grn) AND (EXISTS (SELECT 1 FROM group_members o WHERE o.group_grn = m.of_grn AND o.member_grn = r.owner_grn)
           OR EXISTS (SELECT 1 FROM project_members o WHERE o.project_grn = m.of_grn AND o.member_grn = r.owner_grn)))
ORDER BY m.member_grn, m.of_grn LIMIT @most;
