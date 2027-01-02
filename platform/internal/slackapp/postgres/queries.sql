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

-- name: FindChannels :many
-- The channels Slack answered, each with the ID it has or gets here.
INSERT INTO slack_channels (team_id, channel, private, other_company, app_in, name, read_at)
SELECT @team_id::text, f.channel, f.private, f.other_company, f.app_in, nullif(f.name, ''), @at::timestamptz
FROM (SELECT unnest(@channels::text[]) AS channel, unnest(@private::boolean[]) AS private,
             unnest(@other_company::boolean[]) AS other_company, unnest(@app_in::boolean[]) AS app_in,
             unnest(@names::text[]) AS name) f
ORDER BY f.channel
ON CONFLICT (team_id, channel) DO UPDATE
SET private = excluded.private, other_company = excluded.other_company, app_in = excluded.app_in,
    name = excluded.name, read_at = excluded.read_at
RETURNING id, channel, private, other_company, app_in, name, read_at;

-- name: ListUsedChannels :many
-- The channels some bot was given.
SELECT c.id, c.channel, c.private, c.other_company, c.app_in, c.name, c.read_at FROM slack_channels c
WHERE c.team_id = @team_id AND EXISTS (SELECT 1 FROM slack_channel_bots b WHERE b.channel_id = c.id);

-- name: ListBotsOfChannels :many
-- The bots of those channels, each as it is shown, and what keeps it from
-- being called there.
SELECT b.channel_id, b.bot_grn, coalesce(r.name, p.name, o.name, '')::text AS name, coalesce(r.look, l.look) AS look,
       r.owner_grn AS owner, coalesce(c.unnamed_bot = b.bot_grn, false)::boolean AS picked,
       EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = b.bot_grn)::boolean AS off,
       EXISTS (SELECT 1 FROM connection_bots g
               WHERE g.org_grn = w.org_grn AND g.name = w.name AND g.bot_grn = b.bot_grn)::boolean AS given
FROM slack_channel_bots b
JOIN slack_channels c ON c.id = b.channel_id
JOIN slack_workspaces w ON w.team_id = c.team_id
LEFT JOIN registered_bots r ON r.grn = b.bot_grn AND r.org_grn = w.org_grn AND r.state = 'active'
LEFT JOIN placed_bots p ON p.grn = b.bot_grn AND p.org_grn = w.org_grn
LEFT JOIN bots o ON o.grn = b.bot_grn AND o.org_grn = w.org_grn
LEFT JOIN bot_looks l ON l.grn = b.bot_grn
WHERE c.id = ANY (@ids::uuid[])
ORDER BY b.channel_id, b.bot_grn;

-- name: HoldGift :one
-- Whether the bot, which has the workspace's connection and then keeps it
-- until the transaction ends, runs on its owner's computer.
SELECT EXISTS (SELECT 1 FROM registered_bots r WHERE r.grn = g.bot_grn AND r.state = 'active')::boolean AS on_computer
FROM connection_bots g
WHERE g.org_grn = @org_grn AND g.name = @connection AND g.bot_grn = @bot_grn
FOR SHARE OF g;

-- name: LockChannel :one
-- The channel of one of the organization's workspaces, and who was picked.
SELECT c.unnamed_bot FROM slack_channels c
JOIN slack_workspaces w ON w.team_id = c.team_id
WHERE c.id = @id AND w.org_grn = @org_grn
FOR UPDATE OF c;

-- name: ListBotsOfChannel :many
SELECT bot_grn FROM slack_channel_bots WHERE channel_id = @channel_id ORDER BY bot_grn;

-- name: GiveChannel :exec
INSERT INTO slack_channel_bots (channel_id, bot_grn, outside_when_given)
VALUES (@channel_id, @bot_grn, @outside_when_given)
ON CONFLICT DO NOTHING;

-- name: TakeChannel :exec
DELETE FROM slack_channel_bots WHERE channel_id = @channel_id AND bot_grn = @bot_grn;

-- name: PickUnnamed :exec
UPDATE slack_channels SET unnamed_bot = sqlc.narg('bot_grn') WHERE id = @id;

-- name: HoldNamedChannel :one
-- A channel by Slack's ID of it, and whether some bot was given it.
SELECT c.id, EXISTS (SELECT 1 FROM slack_channel_bots b WHERE b.channel_id = c.id)::boolean AS given FROM slack_channels c
WHERE c.team_id = @team_id AND c.channel = @channel
FOR KEY SHARE;

-- name: LockMessage :exec
-- What writes, and what deletes, one message of a channel take turns.
SELECT pg_advisory_xact_lock(hashtextextended('slack-message ' || @channel_id::uuid::text || ' ' || @ts::text, 0));

-- name: MessageTaken :one
-- Whether the message is kept already, or is gone.
SELECT (EXISTS (SELECT 1 FROM slack_words w WHERE w.channel_id = @channel_id AND w.ts = @ts)
     OR EXISTS (SELECT 1 FROM slack_words_gone g WHERE g.channel_id = @channel_id AND g.ts = @ts))::boolean AS taken;

-- name: GetThread :one
SELECT id, bot_grn FROM slack_threads WHERE channel_id = @channel_id AND thread = @thread;

-- name: CallInThread :one
INSERT INTO slack_threads (channel_id, thread, bot_grn, called_at)
VALUES (@channel_id, @thread, @bot_grn, @called_at)
ON CONFLICT (channel_id, thread) DO UPDATE
SET bot_grn = excluded.bot_grn, called_at = greatest(slack_threads.called_at, excluded.called_at)
RETURNING id;

-- name: AddCall :one
INSERT INTO slack_calls (org_grn, user_grn, bot_grn, team_id, channel, ts, called_at)
VALUES (@org_grn, @user_grn, @bot_grn, @team_id, @channel, @ts, @called_at)
RETURNING id;

-- name: AddWords :exec
INSERT INTO slack_words (id, org_grn, channel_id, thread_id, ts, user_grn, call_id, said, key_version, left_out, written_at, goes_at)
VALUES (@id, @org_grn, @channel_id, @thread_id, @ts, @user_grn, @call_id, @said, @key_version, @left_out, @written_at, @goes_at);

-- name: CountNotGiven :execrows
UPDATE slack_threads t SET not_given = t.not_given + 1
FROM slack_channels c
WHERE c.id = t.channel_id AND c.team_id = @team_id AND c.channel = @channel AND t.thread = @thread;

-- name: MarkGone :exec
INSERT INTO slack_words_gone (channel_id, ts, gone_at) VALUES (@channel_id, @ts, now())
ON CONFLICT DO NOTHING;

-- name: DeleteWords :exec
DELETE FROM slack_words WHERE channel_id = @channel_id AND ts = @ts;

-- name: DeleteOldWords :execrows
-- What has no time left, and what was read by runs that are all over for
-- that long. A run with an ask that waits is not over.
DELETE FROM slack_words WHERE id IN (
    SELECT w.id FROM slack_words w
    WHERE w.goes_at <= @now::timestamptz
       OR EXISTS (SELECT 1 FROM slack_words_given g WHERE g.word_id = w.id)
          AND NOT EXISTS (
              SELECT 1 FROM slack_words_given g JOIN bot_runs r ON r.id = g.run_id
              WHERE g.word_id = w.id AND (r.ended_at IS NULL OR r.ended_at > @read_before::timestamptz
                  OR EXISTS (SELECT 1 FROM connection_calls c WHERE c.run_id = r.id AND c.state = 'waiting')))
    ORDER BY w.goes_at
    LIMIT @max
    FOR UPDATE SKIP LOCKED
);

-- name: DeleteOldGone :exec
DELETE FROM slack_words_gone WHERE gone_at < @before;

-- name: DeleteOldAnswers :exec
-- Answers nobody took, as where the app was taken out of the deployment.
DELETE FROM slack_answers WHERE said_at < @before;

-- name: DeleteOldCalls :exec
DELETE FROM slack_calls WHERE called_at < @before;

-- name: DeleteOldThreads :exec
DELETE FROM slack_threads t WHERE t.called_at < @before
  AND NOT EXISTS (SELECT 1 FROM slack_words w WHERE w.thread_id = t.id);

-- name: PutInInbox :exec
-- A call as a row of the bot's Inbox, which is what may start it.
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
VALUES (@bot_grn, @org_grn::text, 'slack', @bot_grn::text || '/slack-thread/' || @thread_id::uuid, 'slack_call', @call_id);

-- name: AddLine :exec
-- garam's line about a call, looked at now.
INSERT INTO slack_lines (call_id, channel_id, thread)
SELECT @call_id, t.channel_id, t.thread FROM slack_threads t WHERE t.id = @thread_id
ON CONFLICT (call_id) DO UPDATE SET next_at = now(), starts = slack_lines.starts + 1;

-- name: WaitingCalls :many
-- The calls of a bot that no run was started for, those never weighed
-- first. One is over where nothing may start any more: its words are gone
-- or its row was put aside, or it has left the channel, which the bot, or
-- the connection, is given no more. Who called is asked about by who starts
-- it.
SELECT i.id, c.id AS call_id, c.user_grn, w.thread_id,
    (w.id IS NULL OR i.done_at IS NOT NULL)::boolean AS over,
    (NOT EXISTS (SELECT 1 FROM slack_channel_bots b
            JOIN slack_channels ch ON ch.id = b.channel_id
            JOIN slack_workspaces s ON s.team_id = ch.team_id
            JOIN connection_bots g ON g.org_grn = s.org_grn AND g.name = s.name AND g.bot_grn = b.bot_grn
            WHERE b.channel_id = w.channel_id AND b.bot_grn = c.bot_grn))::boolean AS lost
FROM inbox_rows i
JOIN slack_calls c ON c.id = i.of_id
LEFT JOIN slack_words w ON w.call_id = c.id
WHERE i.owner_grn = @bot_grn AND i.org_grn = @org_grn::text AND i.kind = 'slack' AND NOT i.started
  AND (sqlc.narg('row_id')::uuid IS NULL AND (i.weigh_after IS NULL OR i.weigh_after <= now()) OR i.id = sqlc.narg('row_id')::uuid)
ORDER BY i.weigh_after NULLS FIRST, i.seq
LIMIT @most;

-- name: HoldWaitingCall :one
SELECT of_id FROM inbox_rows
WHERE id = @id AND owner_grn = @bot_grn AND org_grn = @org_grn::text AND kind = 'slack' AND NOT started
FOR UPDATE;

-- name: HoldWords :one
-- What a call said, which is deleted only after this transaction.
SELECT id FROM slack_words WHERE call_id = @call_id FOR SHARE;

-- name: CloseCalls :exec
-- Rows that start nothing any more, and why, which their line then says.
WITH closed AS (
    UPDATE inbox_rows SET started = true WHERE id = ANY (@ids::uuid[]) AND NOT started RETURNING of_id
)
UPDATE slack_lines l SET closed = @why::text, next_at = now() FROM closed WHERE l.call_id = closed.of_id;

-- name: HoldConversation :many
-- The runs of the latest conversation the bot had in the thread, with who
-- asked in each, where none of the words it was given is gone. One of those
-- is held, so that what deletes another waits until this run is there to
-- be stopped.
WITH latest AS (
    SELECT g.conversation FROM slack_words_given g JOIN slack_words w ON w.id = g.word_id JOIN bot_runs r ON r.id = g.run_id
    WHERE w.thread_id = @thread_id AND g.bot_grn = @bot_grn
    ORDER BY r.begun_at DESC
    LIMIT 1
    FOR SHARE OF g
)
SELECT r.conversation::text AS conversation, r.outside,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = r.id ORDER BY a.who_grn)::text[] AS askers
FROM bot_runs r JOIN latest l ON r.conversation = l.conversation::text
WHERE r.bot_grn = @bot_grn AND (coalesce(r.ended, '') <> 'not_begun' OR r.outside);

-- name: GiveWords :execrows
-- What a run of a call is given: everything kept of its thread, where the
-- call's own words are.
INSERT INTO slack_words_given (word_id, conversation, org_grn, bot_grn, run_id)
SELECT w.id, r.conversation::uuid, r.org_grn, r.bot_grn, r.id
FROM bot_runs r
JOIN bot_run_rows o ON o.run_id = r.id
JOIN inbox_rows i ON i.id = o.row_id
JOIN slack_words called ON called.call_id = i.of_id
JOIN slack_words w ON w.thread_id = called.thread_id
WHERE r.id = @run_id AND r.kind = 'slack'
FOR KEY SHARE OF w, called
ON CONFLICT (word_id, conversation) DO UPDATE SET run_id = excluded.run_id;

-- name: CallOfRun :one
-- The call of a run, and the thread it is answered in.
SELECT l.call_id, l.channel_id, l.thread FROM bot_run_rows o
JOIN inbox_rows i ON i.id = o.row_id
JOIN slack_lines l ON l.call_id = i.of_id
WHERE o.run_id = @run_id;

-- name: KeepAnswer :exec
INSERT INTO slack_answers (call_id, org_grn, bot_grn, run_id, channel_id, thread, said, key_version)
VALUES (@call_id, @org_grn, @bot_grn, @run_id, @channel_id, @thread, @said, @key_version)
ON CONFLICT (call_id) DO UPDATE SET run_id = excluded.run_id, said = excluded.said, key_version = excluded.key_version,
    said_at = now(), next_at = now();

-- name: EndAnswer :exec
-- What came of the bot's last words, where they are no call of the
-- connection: empty where they are.
UPDATE slack_lines SET answer = sqlc.narg('answer'), next_at = now() WHERE call_id = @call_id;

-- name: DropAnswer :exec
DELETE FROM slack_answers WHERE call_id = @call_id AND run_id = @run_id;

-- name: TakeLineTurn :one
-- The turn to write the lines of the organization whose line has waited for
-- the longest, of those whose turn nobody has.
INSERT INTO slack_turns AS t (org_grn, sort, holder, until)
SELECT c.org_grn, 'lines', @holder::uuid, now() + @lease::interval
FROM slack_lines l JOIN slack_calls c ON c.id = l.call_id
WHERE l.next_at <= now()
  AND NOT EXISTS (SELECT 1 FROM slack_turns h WHERE h.org_grn = c.org_grn AND h.sort = 'lines' AND h.until > now())
ORDER BY l.next_at LIMIT 1
ON CONFLICT (org_grn, sort) DO UPDATE SET holder = excluded.holder, until = excluded.until WHERE t.until <= now()
RETURNING t.org_grn, now()::timestamptz AS at;

-- name: TakeAnswerTurn :one
-- As TakeLineTurn, for the bots' answers.
INSERT INTO slack_turns AS t (org_grn, sort, holder, until)
SELECT a.org_grn, 'answers', @holder::uuid, now() + @lease::interval
FROM slack_answers a
WHERE a.next_at <= now()
  AND NOT EXISTS (SELECT 1 FROM slack_turns h WHERE h.org_grn = a.org_grn AND h.sort = 'answers' AND h.until > now())
ORDER BY a.next_at LIMIT 1
ON CONFLICT (org_grn, sort) DO UPDATE SET holder = excluded.holder, until = excluded.until WHERE t.until <= now()
RETURNING t.org_grn, now()::timestamptz AS at;

-- name: KeepTurn :execrows
-- No row where the turn is another's.
UPDATE slack_turns SET until = now() + @lease::interval
WHERE org_grn = @org_grn AND sort = @sort AND holder = @holder AND until > now();

-- name: EndTurn :exec
DELETE FROM slack_turns WHERE org_grn = @org_grn AND sort = @sort AND holder = @holder;

-- name: ClaimAnswer :one
-- The next answer of an organization to hand over.
UPDATE slack_answers a SET next_at = now() + @lease::interval
FROM (
    SELECT n.call_id FROM slack_answers n WHERE n.org_grn = @org_grn AND n.next_at <= @due ORDER BY n.next_at LIMIT 1 FOR UPDATE SKIP LOCKED
) next, slack_channels c, slack_workspaces w
WHERE a.call_id = next.call_id AND c.id = a.channel_id AND w.team_id = c.team_id
RETURNING a.call_id, a.org_grn, a.bot_grn, a.run_id, a.channel_id, a.thread, a.said, a.key_version, a.said_at, w.name AS connection;

-- name: ClaimLine :one
-- The next line of an organization to look at, and how the work of its call
-- stands.
WITH next AS (
    SELECT n.call_id FROM slack_lines n JOIN slack_calls o ON o.id = n.call_id
    WHERE o.org_grn = @org_grn AND n.next_at <= @due ORDER BY n.next_at LIMIT 1 FOR UPDATE OF n SKIP LOCKED
), held AS (
    UPDATE slack_lines l SET next_at = now() + @lease::interval FROM next WHERE l.call_id = next.call_id
    RETURNING l.call_id, l.channel_id, l.thread, l.closed, l.answer, l.says, l.ts, l.starts
)
SELECT h.call_id, h.channel_id, h.thread, coalesce(h.closed, '')::text AS closed, coalesce(h.answer, '')::text AS answer, h.says, coalesce(h.ts, '')::text AS ts, h.starts,
    ch.channel, w.team_id, w.org_grn, w.name, w.bot_user, w.installed_at,
    c.called_at,
    EXISTS (SELECT 1 FROM slack_words s WHERE s.call_id = h.call_id)::boolean AS words,
    EXISTS (SELECT 1 FROM slack_words_gone g WHERE g.channel_id = h.channel_id AND g.ts = c.ts)::boolean AS deleted,
    EXISTS (SELECT 1 FROM slack_answers a WHERE a.call_id = h.call_id)::boolean AS answering,
    (run.id IS NOT NULL)::boolean AS has_run,
    coalesce(run.ended, '')::text AS ended, coalesce(run.begun, false)::boolean AS begun,
    coalesce(made.state, '')::text AS made, (made.ended_at IS NOT NULL)::boolean AS made_over
FROM held h
JOIN slack_calls c ON c.id = h.call_id
JOIN slack_channels ch ON ch.id = h.channel_id
JOIN slack_workspaces w ON w.team_id = ch.team_id
LEFT JOIN inbox_rows i ON i.of_type = 'slack_call' AND i.of_id = h.call_id
LEFT JOIN LATERAL (
    SELECT r.id, r.ended, (t.begun_at IS NOT NULL) AS begun FROM bot_run_rows o
    JOIN bot_runs r ON r.id = o.run_id
    LEFT JOIN bot_chat_turns t ON t.id = r.turn_id
    WHERE o.row_id = i.id AND r.restarted_at IS NULL
    ORDER BY (r.ended_at IS NULL) DESC, r.begun_at DESC
    LIMIT 1
) run ON true
LEFT JOIN connection_calls made ON made.org_grn = c.org_grn AND made.bot_grn = c.bot_grn AND made.request_id = run.id;

-- name: KeepLine :exec
UPDATE slack_lines SET says = @says, ts = sqlc.narg('ts'), next_at = now() + @after::interval WHERE call_id = @call_id;

-- name: EndLine :exec
DELETE FROM slack_lines WHERE call_id = @call_id AND starts = @starts;

-- name: AddNotice :exec
-- What somebody in a channel is told alone, once in ten minutes.
INSERT INTO slack_notices (team_id, channel, slack_user, thread, says)
SELECT w.team_id, @channel, @slack_user, sqlc.narg('thread'), @says FROM slack_workspaces w
WHERE w.team_id = @team_id AND w.org_grn = @org_grn
ON CONFLICT (team_id, channel, slack_user) DO UPDATE SET thread = excluded.thread, says = excluded.says, at = now(), sent = false
WHERE slack_notices.at <= now() - @every::interval;

-- name: TakeNotices :many
-- The notices to send, each once: one that is taken is not sent again.
UPDATE slack_notices n SET sent = true
FROM (
    SELECT o.team_id, o.channel, o.slack_user FROM slack_notices o WHERE NOT o.sent ORDER BY o.at LIMIT @most FOR UPDATE SKIP LOCKED
) next, slack_workspaces w
WHERE n.team_id = next.team_id AND n.channel = next.channel AND n.slack_user = next.slack_user AND w.team_id = n.team_id
RETURNING n.channel, n.slack_user, coalesce(n.thread, '')::text AS thread, n.says,
    w.team_id, w.org_grn, w.name, w.bot_user, w.installed_at;

-- name: ForgetNotices :exec
DELETE FROM slack_notices WHERE at <= now() - @every::interval;

-- name: ListCalls :many
-- A bot's rows of calls, the latest per_link of each of the most threads
-- that has such rows, that of the newest row first, from after the place
-- given; with a link its rows alone, each listed for itself. With a run it
-- is the row that the run is on and no other.
WITH mine AS (
    SELECT i.id, i.of_id, i.link, i.at, i.read_at, i.done_at, i.later, i.started,
        CASE WHEN @link::text = '' THEN i.link ELSE i.id::text END AS together
    FROM inbox_rows i
    WHERE i.owner_grn = @bot_grn AND i.org_grn = @org_grn::text AND i.of_type = 'slack_call'
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
        AND (sqlc.narg('started')::boolean IS NULL OR i.started = sqlc.narg('started')::boolean)
        AND (@link::text = '' OR i.link = @link::text)
        AND (sqlc.narg('run_id')::uuid IS NULL
            OR i.id IN (SELECT o.row_id FROM bot_run_rows o WHERE o.run_id = sqlc.narg('run_id')::uuid))
), listed AS (
    SELECT newest.together FROM (
        SELECT DISTINCT ON (mine.together) mine.together, mine.at, mine.id FROM mine
        ORDER BY mine.together, mine.at DESC, mine.id
    ) newest
    WHERE sqlc.narg('after_at')::timestamptz IS NULL OR newest.at < sqlc.narg('after_at')::timestamptz
        OR (newest.at = sqlc.narg('after_at')::timestamptz AND newest.id > sqlc.narg('after_id')::uuid)
    ORDER BY newest.at DESC, newest.id
    LIMIT @most
)
SELECT r.id AS row_id, c.id, c.user_grn, r.link, r.at, r.read_at, r.done_at, r.later, r.started,
    w.team_id, w.org_grn, w.name, w.bot_user, w.installed_at, ch.id AS channel_id,
    coalesce(t.not_given, 0)::bigint AS not_given
FROM (
    SELECT mine.*, row_number() OVER (PARTITION BY mine.together ORDER BY mine.at DESC, mine.id) AS nth
    FROM mine JOIN listed ON listed.together = mine.together
) r
JOIN slack_calls c ON c.id = r.of_id
LEFT JOIN slack_workspaces w ON w.team_id = c.team_id AND w.org_grn = c.org_grn
LEFT JOIN slack_channels ch ON ch.team_id = w.team_id AND ch.channel = c.channel
LEFT JOIN slack_words said ON said.call_id = c.id
LEFT JOIN slack_threads t ON t.id = said.thread_id
WHERE r.nth <= @per_link::bigint
ORDER BY r.at DESC, r.id;

-- name: CountUnreadCalls :one
SELECT count(*) FROM inbox_rows i
WHERE i.owner_grn = @bot_grn AND i.org_grn = @org_grn::text AND i.of_type = 'slack_call'
    AND i.read_at IS NULL AND i.done_at IS NULL AND (i.later IS NULL OR i.later <= now())
    AND (sqlc.narg('run_id')::uuid IS NULL
        OR i.id IN (SELECT o.row_id FROM bot_run_rows o WHERE o.run_id = sqlc.narg('run_id')::uuid));

-- name: WordsOfCalls :many
-- What was asked in each of the calls, and what the bot's conversation was
-- given beside it until the run of the call ended, the earliest first.
SELECT of.call_id::uuid AS of_call, w.id, w.org_grn, w.user_grn, w.call_id, w.said, w.key_version, w.left_out, w.written_at
FROM (
    SELECT own.call_id, own.id AS word_id FROM slack_words own WHERE own.call_id = ANY (@calls::uuid[])
    UNION
    SELECT i.of_id, g.word_id FROM inbox_rows i
    JOIN bot_run_rows o ON o.row_id = i.id
    JOIN bot_runs r ON r.id = o.run_id
    JOIN slack_words_given g ON g.conversation = CASE WHEN r.kind = 'slack' THEN r.conversation::uuid END
    JOIN slack_words beside ON beside.id = g.word_id AND beside.written_at <= coalesce(r.ended_at, 'infinity')
    WHERE i.of_type = 'slack_call' AND i.of_id = ANY (@calls::uuid[])
) of
JOIN slack_words w ON w.id = of.word_id
ORDER BY w.written_at, w.id;

-- name: ChannelsOfRuns :many
-- The channels that runs were called in, by garam's ID, where it is known
-- still.
SELECT o.run_id, ch.id AS channel_id
FROM bot_run_rows o
JOIN inbox_rows i ON i.id = o.row_id
JOIN slack_calls c ON c.id = i.of_id
LEFT JOIN slack_workspaces w ON w.team_id = c.team_id AND w.org_grn = c.org_grn
LEFT JOIN slack_channels ch ON ch.team_id = w.team_id AND ch.channel = c.channel
WHERE o.run_id = ANY (@runs::uuid[]) AND c.org_grn = @org_grn;

-- name: ListCallable :many
-- The names of the bots that answer a call in the channel now.
SELECT coalesce(r.name, p.name, o.name, '')::text AS name
FROM slack_channel_bots b
JOIN slack_channels c ON c.id = b.channel_id
JOIN slack_workspaces w ON w.team_id = c.team_id
JOIN connection_bots g ON g.org_grn = w.org_grn AND g.name = w.name AND g.bot_grn = b.bot_grn
LEFT JOIN registered_bots r ON r.grn = b.bot_grn AND r.org_grn = w.org_grn AND r.state = 'active'
LEFT JOIN placed_bots p ON p.grn = b.bot_grn AND p.org_grn = w.org_grn
LEFT JOIN bots o ON o.grn = b.bot_grn AND o.org_grn = w.org_grn
WHERE c.team_id = @team_id AND c.channel = @channel
  AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = b.bot_grn)
ORDER BY 1, b.bot_grn;
