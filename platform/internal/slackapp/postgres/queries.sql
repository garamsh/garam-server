-- garam's own Slack app (ADR-0478): the workspace each of its connections
-- is of, the members linked there, and the events that changed something.

-- name: LockWorkspace :exec
-- Held by whoever binds a connection to the workspace or revokes a token
-- of it, whether or not it has a row.
SELECT pg_advisory_xact_lock(hashtextextended('slack-workspace ' || @team_id::text, 0));

-- name: GetWorkspace :one
SELECT team_id, org_grn, name, bot_user, installed_at FROM slack_workspaces
WHERE team_id = @team_id;

-- name: GetWorkspaceOfOrg :one
SELECT team_id, org_grn, name, bot_user, installed_at FROM slack_workspaces
WHERE org_grn = @org_grn;

-- name: BindWorkspace :exec
INSERT INTO slack_workspaces (team_id, org_grn, name, bot_user, installed_at)
VALUES (@team_id, @org_grn, @name, @bot_user, @installed_at)
ON CONFLICT (team_id) DO UPDATE
SET bot_user = EXCLUDED.bot_user, installed_at = EXCLUDED.installed_at
WHERE slack_workspaces.org_grn = EXCLUDED.org_grn AND slack_workspaces.name = EXCLUDED.name;

-- name: TakeEvent :execrows
INSERT INTO slack_events (event_id) VALUES (@event_id) ON CONFLICT DO NOTHING;

-- name: ForgetEvents :exec
DELETE FROM slack_events WHERE taken_at < now() - interval '1 day';

-- name: EndLinks :execrows
DELETE FROM slack_people WHERE team_id = @team_id AND slack_user = ANY (@slack_users::text[]) AND linked_at < @before;

-- name: GetWriter :one
-- The workspace's connection, and the member whose own account there the
-- writer is, where they are an active member of its organization.
SELECT w.org_grn, w.name, w.bot_user, w.installed_at, m.user_grn
FROM slack_workspaces w
LEFT JOIN slack_people p ON p.team_id = w.team_id AND p.slack_user = @slack_user
LEFT JOIN org_members m ON m.org_grn = w.org_grn AND m.user_grn = p.user_grn AND m.suspended_at IS NULL
WHERE w.team_id = @team_id;
