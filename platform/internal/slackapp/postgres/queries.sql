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

-- name: GetLink :one
SELECT p.slack_user, p.linked_at, p.name, p.named_at FROM slack_people p
WHERE p.org_grn = @org_grn AND p.user_grn = @user_grn;

-- name: KeepName :exec
UPDATE slack_people SET name = @name::text, named_at = @at WHERE team_id = @team_id AND slack_user = @slack_user;

-- name: ForgetNames :exec
-- One somebody holds is left to the next.
UPDATE slack_people p SET name = NULL, named_at = NULL
FROM (SELECT was.team_id, was.slack_user FROM slack_people was WHERE was.named_at < @before FOR UPDATE SKIP LOCKED) old
WHERE p.team_id = old.team_id AND p.slack_user = old.slack_user;

-- name: GetLastTry :one
SELECT id, started_at, ended FROM slack_link_tries
WHERE org_grn = @org_grn AND user_grn = @user_grn AND started_at > @since;

-- name: BeginTry :exec
INSERT INTO slack_link_tries (org_grn, user_grn, session_id, started_at, state_hash, nonce_hash)
VALUES (@org_grn, @user_grn, @session_id, @started_at, @state_hash, @nonce_hash)
ON CONFLICT (org_grn, user_grn) DO UPDATE
SET id = gen_random_uuid(), session_id = EXCLUDED.session_id, started_at = EXCLUDED.started_at,
    state_hash = EXCLUDED.state_hash, nonce_hash = EXCLUDED.nonce_hash, ended = NULL;

-- name: ForgetTries :exec
DELETE FROM slack_link_tries WHERE started_at < @before;

-- name: SpendTry :one
-- The nonce's digest is read as it was before the row was emptied of it.
WITH found AS (
    SELECT was.id, was.nonce_hash FROM slack_link_tries was
    WHERE was.state_hash = @state_hash AND was.session_id = @session_id AND was.started_at > @since AND was.ended IS NULL
    FOR UPDATE
)
UPDATE slack_link_tries t SET state_hash = NULL, nonce_hash = NULL
FROM found WHERE t.id = found.id
RETURNING t.id, t.org_grn, t.user_grn, t.started_at, found.nonce_hash;

-- name: EndTry :exec
UPDATE slack_link_tries SET ended = @ended, state_hash = NULL, nonce_hash = NULL WHERE id = @id AND ended IS NULL;

-- name: HoldMember :one
-- Whoever ends or suspends the membership waits, and ends the link after.
SELECT true::bool AS active FROM org_members
WHERE org_grn = @org_grn AND user_grn = @user_grn AND suspended_at IS NULL
FOR SHARE;

-- name: HoldWorkspace :one
SELECT installed_at FROM slack_workspaces WHERE team_id = @team_id AND org_grn = @org_grn FOR SHARE;

-- name: LinkPerson :execrows
INSERT INTO slack_people (team_id, slack_user, org_grn, user_grn, linked_at)
VALUES (@team_id, @slack_user, @org_grn, @user_grn, @linked_at)
ON CONFLICT DO NOTHING;

-- name: GetPerson :one
SELECT user_grn FROM slack_people WHERE team_id = @team_id AND slack_user = @slack_user;

-- name: Unlink :exec
DELETE FROM slack_people WHERE org_grn = @org_grn AND user_grn = @user_grn;

-- name: ListGivenChannels :many
SELECT c.id, c.channel, c.private, c.other_company, c.app_in, c.name, c.read_at, b.outside_when_given,
       w.team_id, w.org_grn, w.name AS connection, w.bot_user, w.installed_at
FROM slack_channel_bots b
JOIN slack_channels c ON c.id = b.channel_id
JOIN slack_workspaces w ON w.team_id = c.team_id
WHERE b.bot_grn = @bot_grn AND w.org_grn = @org_grn
ORDER BY c.id;

-- name: ListChannels :many
SELECT id, channel, private, other_company, app_in, name, read_at FROM slack_channels
WHERE team_id = @team_id AND id = ANY (@ids::uuid[]);

-- name: KeepChannels :exec
-- One somebody holds keeps what it had, and is asked of Slack again.
UPDATE slack_channels c
SET private = f.private, other_company = f.other_company, app_in = f.app_in, name = nullif(f.name, ''), read_at = @at
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@private::boolean[]) AS private, unnest(@other_company::boolean[]) AS other_company,
             unnest(@app_in::boolean[]) AS app_in, unnest(@names::text[]) AS name) f
JOIN (SELECT was.id FROM slack_channels was WHERE was.id = ANY (@ids::uuid[]) ORDER BY was.id FOR UPDATE SKIP LOCKED) held
    ON held.id = f.id
WHERE c.id = f.id;

-- name: ForgetChannels :exec
-- One somebody holds is left to the next.
UPDATE slack_channels c SET private = NULL, other_company = NULL, app_in = NULL, name = NULL, read_at = NULL
FROM (SELECT was.id FROM slack_channels was WHERE was.read_at < @before ORDER BY was.id FOR UPDATE SKIP LOCKED) old
WHERE c.id = old.id;

-- name: GetRooms :one
SELECT slack_user, rooms, rooms_at FROM slack_people WHERE org_grn = @org_grn AND user_grn = @user_grn;

-- name: KeepRooms :exec
UPDATE slack_people SET rooms = @rooms::text[], rooms_at = @at WHERE team_id = @team_id AND slack_user = @slack_user;

-- name: ForgetRooms :exec
-- One somebody holds is left to the next.
UPDATE slack_people p SET rooms = NULL, rooms_at = NULL
FROM (SELECT was.team_id, was.slack_user FROM slack_people was WHERE was.rooms_at < @before
      ORDER BY was.team_id, was.slack_user FOR UPDATE SKIP LOCKED) old
WHERE p.team_id = old.team_id AND p.slack_user = old.slack_user;

-- name: TakeTurn :one
-- Posts to one channel go a second apart, whichever replica sends them:
-- each takes the next second under the row's lock, and waits for it.
UPDATE slack_channels SET next_post_at = greatest(next_post_at, clock_timestamp()) + interval '1 second'
WHERE id = @id AND (next_post_at IS NULL OR next_post_at < clock_timestamp() + @within::interval)
RETURNING greatest(next_post_at - interval '1 second' - clock_timestamp(), interval '0')::interval AS wait;

-- name: HoldBack :exec
UPDATE slack_channels SET next_post_at = greatest(next_post_at, clock_timestamp() + @held::interval) WHERE id = @id;

-- name: GetBotFace :one
-- The bot's name and look, by whichever of garam's records it has.
SELECT coalesce(r.name, p.name, b.name, '')::text AS name, coalesce(r.look, l.look) AS look, r.owner_grn AS owner
FROM (SELECT @bot_grn::text AS grn) a
LEFT JOIN registered_bots r ON r.grn = a.grn AND r.org_grn = @org_grn::text AND r.state = 'active'
LEFT JOIN placed_bots p ON p.grn = a.grn AND p.org_grn = @org_grn::text
LEFT JOIN bots b ON b.grn = a.grn AND b.org_grn = @org_grn::text
LEFT JOIN bot_looks l ON l.grn = a.grn;

-- name: GetPictureOf :one
SELECT id FROM slack_pictures WHERE team_id = @team_id AND look = @look;

-- name: AddPicture :exec
INSERT INTO slack_pictures (id, team_id, look) VALUES (@id, @team_id, @look) ON CONFLICT DO NOTHING;

-- name: GetPicture :one
SELECT look FROM slack_pictures WHERE id = @id;
