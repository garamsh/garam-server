-- An organization's app connections (ADR 0342): every token, client
-- secret and verifier here is sealed and bound to its row.

-- name: DeleteLapsedConnectionFlows :exec
DELETE FROM connection_flows
WHERE org_grn = @org_grn AND expires_at <= now();

-- name: CountConnectionFlows :one
SELECT count(*) FROM connection_flows
WHERE org_grn = @org_grn;

-- name: InsertConnectionFlow :exec
INSERT INTO connection_flows (state_hash, org_grn, name, provider, scopes, user_grn,
    sealed_verifier, client_id, sealed_client_secret, expires_at)
VALUES (@state_hash, @org_grn, @name, @provider, @scopes, @user_grn,
    @sealed_verifier, sqlc.narg('client_id'), sqlc.narg('sealed_client_secret'), @expires_at);

-- The live flow the hash names that user started, spent.
-- name: TakeConnectionFlow :one
DELETE FROM connection_flows
WHERE state_hash = @state_hash AND user_grn = @user_grn AND expires_at > now()
RETURNING org_grn, name, provider, scopes, user_grn, sealed_verifier, client_id,
    sealed_client_secret, expires_at;

-- name: GetConnection :one
SELECT org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called
FROM connections
WHERE org_grn = @org_grn AND name = @name;

-- A notice of a connection, for one who is in the organization. That
-- nobody answers for a bot is told once.
-- name: AddConnectionNotice :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice, subject)
SELECT @owner_grn::text, @org_grn::text, 'event', @link::text, 'connection_notice', gen_random_uuid(),
    @notice::text, @subject::text
WHERE EXISTS (SELECT 1 FROM cowork_parties p
    WHERE p.org_grn = @org_grn::text AND p.grn = @owner_grn::text AND p.active)
ON CONFLICT (owner_grn, link) WHERE notice = 'nobody_answers' DO NOTHING;

-- Whether anyone was told that nobody answers for the bot, and nobody
-- answers for it since.
-- name: NobodyAnswersTold :one
SELECT EXISTS (SELECT 1 FROM inbox_rows
    WHERE org_grn = @org_grn::text AND link = @link::text AND notice = 'nobody_answers');

-- name: LockConnection :one
SELECT org_grn, name, provider, scopes, connected_by, connected_at, status, client_id,
    sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token, allow_all_bots,
    account, number, called
FROM connections
WHERE org_grn = @org_grn AND name = @name
FOR UPDATE;

-- name: ListConnections :many
SELECT name, provider, scopes, connected_by, connected_at, status, allow_all_bots, account, number, called
FROM connections
WHERE org_grn = @org_grn
ORDER BY name;

-- name: CountConnections :one
SELECT count(*) FROM connections
WHERE org_grn = @org_grn;

-- name: UpsertConnection :exec
INSERT INTO connections (org_grn, name, provider, scopes, connected_by, connected_at, status,
    client_id, sealed_client_secret, sealed_access_token, access_expires_at, sealed_refresh_token,
    account, called)
VALUES (@org_grn, @name, @provider, @scopes, @connected_by, @connected_at, 'connected',
    sqlc.narg('client_id'), sqlc.narg('sealed_client_secret'), @sealed_access_token,
    sqlc.narg('access_expires_at'), sqlc.narg('sealed_refresh_token'), sqlc.narg('account'), @called)
ON CONFLICT (org_grn, name) DO UPDATE
SET scopes = EXCLUDED.scopes, connected_by = EXCLUDED.connected_by,
    connected_at = EXCLUDED.connected_at, status = 'connected',
    client_id = EXCLUDED.client_id, sealed_client_secret = EXCLUDED.sealed_client_secret,
    sealed_access_token = EXCLUDED.sealed_access_token,
    access_expires_at = EXCLUDED.access_expires_at,
    sealed_refresh_token = EXCLUDED.sealed_refresh_token, account = EXCLUDED.account,
    called = EXCLUDED.called, number = nextval('connection_numbers'), updated_at = now();

-- name: UpdateConnectionTokens :exec
UPDATE connections
SET sealed_access_token = @sealed_access_token, access_expires_at = sqlc.narg('access_expires_at'),
    sealed_refresh_token = sqlc.narg('sealed_refresh_token'), updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: MarkConnectionReconnectNeeded :exec
UPDATE connections
SET status = 'reconnect_needed', updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteConnection :one
DELETE FROM connections c
WHERE c.org_grn = @org_grn AND c.name = @name
RETURNING c.org_grn, c.name, c.provider, c.scopes, c.connected_by, c.connected_at, c.status, c.client_id,
    c.sealed_client_secret, c.sealed_access_token, c.access_expires_at, c.sealed_refresh_token, c.allow_all_bots,
    c.account, c.number, c.called,
    -- The workspace's row goes in the same statement, and is read as it was.
    COALESCE((SELECT w.team_id FROM slack_workspaces w
              WHERE w.org_grn = c.org_grn AND w.name = c.name), '')::text AS workspace;

-- name: TakeConnectionsOf :many
DELETE FROM connections c
WHERE c.connected_by = @user_grn
RETURNING c.org_grn, c.name, c.provider, c.scopes, c.connected_by, c.connected_at, c.status, c.client_id,
    c.sealed_client_secret, c.sealed_access_token, c.access_expires_at, c.sealed_refresh_token, c.allow_all_bots,
    c.account, c.number, c.called,
    -- The workspace's row goes in the same statement, and is read as it was.
    COALESCE((SELECT w.team_id FROM slack_workspaces w
              WHERE w.org_grn = c.org_grn AND w.name = c.name), '')::text AS workspace;

-- name: LockOrgsWithConnections :exec
-- LockPages in internal/org for every organization that has a
-- connection, in the order a user's deletion takes them.
SELECT pg_advisory_xact_lock(hashtextextended(o.org_grn, 0))
FROM (SELECT DISTINCT org_grn FROM connections ORDER BY org_grn) o;

-- name: BoundLockWait :exec
SELECT set_config('lock_timeout', @wait::text, true);

-- name: TakeEveryConnection :many
DELETE FROM connections RETURNING org_grn, name;

-- name: SetConnectionAllowAll :execrows
UPDATE connections
SET allow_all_bots = @allow_all_bots, updated_at = now()
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteConnectionAllowedBots :exec
DELETE FROM connection_allowed_bots
WHERE org_grn = @org_grn AND name = @name;

-- name: InsertConnectionAllowedBot :exec
INSERT INTO connection_allowed_bots (org_grn, name, bot_grn)
VALUES (@org_grn, @name, @bot_grn);

-- The bots the organization's allow lists name that a bots row, a
-- live Bot declaration on one of its records or an active registration
-- with it still holds (garam ADR-0346).
-- name: ListConnectionAllowedBots :many
SELECT a.name, a.bot_grn
FROM connection_allowed_bots a
WHERE a.org_grn = @org_grn
  AND (EXISTS (SELECT 1 FROM bots b WHERE b.grn = a.bot_grn AND b.org_grn = a.org_grn)
       OR EXISTS (SELECT 1 FROM placed_bots p
                  WHERE p.grn = a.bot_grn AND p.id = grn_id(a.bot_grn) AND p.org_grn = a.org_grn)
       OR EXISTS (SELECT 1 FROM registered_bots r
                  WHERE r.grn = a.bot_grn AND r.org_grn = a.org_grn AND r.state = 'active'))
ORDER BY a.name, a.bot_grn;

-- Whether a bots row of the organization, a live Bot declaration on one
-- of its records or an active registration with it holds the bot.
-- name: OrgHoldsBot :one
SELECT (EXISTS (SELECT 1 FROM bots WHERE grn = @bot_grn::text AND org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM placed_bots p
               WHERE p.grn = @bot_grn::text AND p.id = grn_id(@bot_grn::text) AND p.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM registered_bots r
               WHERE r.grn = @bot_grn::text AND r.org_grn = @org_grn::text AND r.state = 'active'))::boolean AS held;

-- name: InsertConnectionEvent :exec
INSERT INTO org_changes (org_grn, event, kind, item, actor_kind, actor_grn)
VALUES (@org_grn, @event::text, 'connectors', @connection::text,
    CASE WHEN sqlc.narg('actor')::text IS NULL THEN 'garam' ELSE 'person' END, sqlc.narg('actor')::text);

-- The record's organization, and whether a live declaration places the
-- bot declared as @bot_id on it.
-- name: GetTokenPlacement :one
SELECT i.org_grn,
       EXISTS (SELECT 1 FROM placed_bots p
               WHERE p.id = @bot_id AND p.instance_grn = i.grn) AS placed
FROM instances i
WHERE i.grn = @instance_grn;

-- name: InsertConnectionTokenEvent :exec
INSERT INTO audit_connection_tokens (org_grn, instance_grn, bot_grn, sandbox_namespace, sandbox_name,
    sandbox_uid, connection, outcome)
VALUES (@org_grn, sqlc.narg('instance_grn'), @bot_grn, sqlc.narg('sandbox_namespace'), sqlc.narg('sandbox_name'),
    sqlc.narg('sandbox_uid'), @connection, @outcome);

-- name: ListConnectionForms :many
SELECT DISTINCT c.provider, c.called, (w.team_id IS NOT NULL)::boolean AS slack_app
FROM connections c
LEFT JOIN slack_workspaces w ON w.org_grn = c.org_grn AND w.name = c.name;

-- name: GetConnectionTools :one
SELECT tools, read_at FROM connection_tools
WHERE org_grn = @org_grn AND name = @name;

-- What a connection listed as it was connected before is dropped.
-- name: DeleteConnectionTools :exec
DELETE FROM connection_tools
WHERE org_grn = @org_grn AND name = @name;

-- One replica reads a list at a time: the claim is taken where the list
-- is older than asked and nobody claimed it lately.
-- name: ClaimConnectionTools :execrows
INSERT INTO connection_tools (org_grn, name, claimed_at)
VALUES (@org_grn, @name, @now::timestamptz)
ON CONFLICT (org_grn, name) DO UPDATE
SET claimed_at = EXCLUDED.claimed_at
WHERE (connection_tools.read_at IS NULL OR connection_tools.read_at < @since::timestamptz)
  AND (connection_tools.claimed_at IS NULL OR connection_tools.claimed_at < @claimed_before::timestamptz);

-- name: PutConnectionTools :exec
UPDATE connection_tools t
SET tools = @tools, read_at = @read_at::timestamptz, claimed_at = NULL
FROM connections c
WHERE t.org_grn = @org_grn AND t.name = @name
  AND c.org_grn = t.org_grn AND c.name = t.name AND c.number = @number;

-- name: ReleaseConnectionTools :exec
UPDATE connection_tools SET claimed_at = @released_to::timestamptz
WHERE org_grn = @org_grn AND name = @name AND claimed_at = @claimed::timestamptz;

-- The connections of a bot's organization whose list has the bot, and
-- what it was given of each, by name.
-- name: ListBotConnections :many
SELECT c.name, c.provider, c.status, c.account, c.called, b.value
FROM connections c
LEFT JOIN connection_bots b ON b.org_grn = c.org_grn AND b.name = c.name AND b.bot_grn = @bot_grn::text
WHERE c.org_grn = @org_grn
  AND (c.allow_all_bots OR EXISTS (SELECT 1 FROM connection_allowed_bots a
                                   WHERE a.org_grn = c.org_grn AND a.name = c.name AND a.bot_grn = @bot_grn::text))
ORDER BY c.name;

-- Every bot given a connection of the organization, of those a bots
-- row, a live Bot declaration or an active registration still holds.
-- name: ListGivenBots :many
SELECT g.name, g.bot_grn, g.value
FROM connection_bots g
WHERE g.org_grn = @org_grn
  AND (EXISTS (SELECT 1 FROM bots b WHERE b.grn = g.bot_grn AND b.org_grn = g.org_grn)
       OR EXISTS (SELECT 1 FROM placed_bots p
                  WHERE p.grn = g.bot_grn AND p.id = grn_id(g.bot_grn) AND p.org_grn = g.org_grn)
       OR EXISTS (SELECT 1 FROM registered_bots r
                  WHERE r.grn = g.bot_grn AND r.org_grn = g.org_grn AND r.state = 'active'))
ORDER BY g.name, g.bot_grn;

-- name: IsBotGiven :one
SELECT EXISTS (SELECT 1 FROM connection_bots
    WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn);

-- Held until the transaction ends, so that two connections of one
-- service are not given to a bot at once.
-- name: LockBotConnections :exec
SELECT pg_advisory_xact_lock(hashtextextended('connection_bots ' || @bot_grn::text, 0));

-- name: PutBotConnection :exec
INSERT INTO connection_bots (org_grn, name, bot_grn, value, set_by)
VALUES (@org_grn, @name, @bot_grn, @value, @set_by)
ON CONFLICT (org_grn, name, bot_grn) DO UPDATE
SET value = excluded.value, set_by = excluded.set_by, set_at = now()
WHERE connection_bots.value <> excluded.value;

-- name: DeleteBotConnection :exec
DELETE FROM connection_bots WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn;

-- Takes the connection from the bots its list no longer has.
-- name: DeleteBotsOffTheList :exec
DELETE FROM connection_bots b
WHERE b.org_grn = @org_grn AND b.name = @name AND NOT b.bot_grn = ANY(@listed::text[]);

-- The owner of the bot's active registration with the organization,
-- where it has one.
-- name: RegistrationOwner :one
SELECT owner_grn FROM registered_bots WHERE grn = @bot_grn AND org_grn = @org_grn::text AND state = 'active';

-- An active member, held until the transaction ends so that a
-- suspension or removal waits for what names them.
-- name: LockActiveMember :one
SELECT u.nickname FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = @user_grn AND m.suspended_at IS NULL
FOR SHARE OF m;

-- name: GetMemberNickname :one
SELECT u.nickname FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.user_grn = @user_grn AND m.suspended_at IS NULL;

-- name: BotValue :one
SELECT value FROM connection_bots WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn;

-- Held until the transaction ends, so that the asks of a bot are counted
-- one at a time.
-- name: LockAsksOf :exec
SELECT pg_advisory_xact_lock(hashtextextended('connection_calls ' || @bot_grn::text, 0));

-- name: CountOpenAsks :one
SELECT count(*) FROM connection_calls WHERE org_grn = @org_grn AND bot_grn = @bot_grn AND state = 'waiting';

-- The run of a call, held so that it is not told to stop while its call
-- is written.
-- name: LockRunOfCall :one
SELECT turn_id, kind, by_person,
    (stop_at IS NOT NULL OR ended_at IS NOT NULL AND NOT (@last::boolean AND ended = 'done'))::boolean AS over
FROM bot_runs
WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn
FOR SHARE;

-- name: GetRunOfCall :one
SELECT kind, by_person FROM bot_runs WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn;

-- name: ListRunAskers :many
SELECT who_grn FROM bot_run_askers WHERE run_id = @run_id ORDER BY who_grn;

-- name: AddCall :one
INSERT INTO connection_calls (id, org_grn, bot_grn, connection, provider, connection_number, tool, run_id,
    turn_id, request_id, askers, was_asked, state, handovers, digest, asked, key_version, handed_at)
VALUES (@id, @org_grn, @bot_grn, @connection, @provider, @connection_number, @tool, @run_id,
    @turn_id, @request_id, @askers, @was_asked, @state::text, @handovers, @digest, @asked, @key_version,
    CASE WHEN @state::text = 'handing' THEN now() END)
RETURNING asked_at;

-- A run that a computer began tells its bot what its asks came to, once
-- none waits or is with the service: a row for each call a person was
-- asked about (ADR-0477 decision 10). Not one told to stop.
-- name: AddAnsweredRows :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
SELECT c.bot_grn, c.org_grn, 'event', c.bot_grn, 'call', c.id FROM connection_calls c
JOIN bot_runs r ON r.id = c.run_id
WHERE c.run_id = ANY(@runs::uuid[]) AND c.was_asked AND r.session_id IS NOT NULL AND r.stop_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM connection_calls w WHERE w.run_id = c.run_id AND w.state IN ('waiting', 'handing'))
ON CONFLICT (owner_grn, of_id) WHERE of_type = 'call' DO UPDATE
    -- A call a person sent again came to something new: its row waits
    -- again.
    SET started = false, at = now(), read_at = NULL, done_at = NULL
    WHERE inbox_rows.at < (SELECT h.handed_at FROM connection_calls h WHERE h.id = EXCLUDED.of_id);

-- The runs with an ask that ended or failed of late, whose rows a press
-- or an answer may not have written.
-- name: ListRunsAnsweredOfLate :many
SELECT run_id FROM connection_calls
WHERE asked IS NOT NULL AND was_asked AND ended_at > now() - interval '1 hour'
UNION
SELECT run_id FROM connection_calls
WHERE state IN ('failed', 'unclear') AND ended_at IS NULL AND handed_at > now() - interval '1 hour';

-- Whether the run was begun for the call.
-- name: RunBegunForCall :one
SELECT EXISTS (SELECT 1 FROM bot_run_rows w JOIN inbox_rows i ON i.id = w.row_id
    WHERE w.run_id = @run_id AND i.of_type = 'call' AND i.of_id = @call_id);

-- name: AddCallInboxRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
VALUES (@owner_grn, @org_grn::text, 'request', @link, 'call', @of_id);

-- name: GetCall :one
SELECT * FROM connection_calls WHERE org_grn = @org_grn AND id = @id;

-- name: GetCalls :many
SELECT * FROM connection_calls WHERE org_grn = @org_grn AND id = ANY(@ids::uuid[]);

-- name: CallOfRequest :one
SELECT * FROM connection_calls
WHERE org_grn = @org_grn AND bot_grn = @bot_grn AND request_id = @request_id;

-- A press moves the row it was shown and no other: the revision, and for
-- a handing over, the connection still given to the bot.
-- name: PressCall :execrows
UPDATE connection_calls c SET state = @state::text, revision = c.revision + 1,
    -- A press that gives no reason keeps what was not known.
    reason = CASE WHEN @state::text IN ('denied', 'ended') THEN coalesce(@reason, c.reason) ELSE @reason END,
    answered_by = sqlc.arg(answered_by)::text,
    allowed_by = CASE WHEN @state::text = 'handing' THEN sqlc.arg(answered_by)::text ELSE c.allowed_by END,
    handovers = c.handovers + CASE WHEN @state::text = 'handing' THEN 1 ELSE 0 END,
    handed_at = CASE WHEN @state::text = 'handing' THEN now() ELSE c.handed_at END,
    ended_at = CASE WHEN @state::text IN ('denied', 'canceled', 'ended') THEN now() END
WHERE c.org_grn = @org_grn AND c.id = @id AND c.revision = @revision
  AND (@state::text <> 'handing' OR EXISTS (SELECT 1 FROM connection_bots g
      WHERE g.org_grn = c.org_grn AND g.name = c.connection AND g.bot_grn = c.bot_grn));

-- The answer of one handing over, which settles the row while nothing
-- was pressed since. One asked that failed or is unclear waits for a
-- press.
-- name: SettleCall :execrows
UPDATE connection_calls SET state = @state::text, reason = @reason, revision = revision + 1,
    asked = @asked, answered = @answered, key_version = @key_version,
    ended_at = CASE WHEN @state::text = 'done' OR NOT was_asked THEN now() END
WHERE org_grn = @org_grn AND id = @id AND handovers = @handovers AND state IN ('handing', 'unclear')
  AND revision = @revision;

-- Why a press is refused whatever the rules say: the work was stopped,
-- its chat is gone, the bot is, or its owner or one who asked is not an
-- active member.
-- name: PressStanding :one
SELECT
    EXISTS (SELECT 1 FROM bot_runs r WHERE r.id = @run_id AND r.stop_at IS NOT NULL)::boolean AS stopped,
    (sqlc.narg('turn_id')::uuid IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM bot_chat_turns t WHERE t.id = sqlc.narg('turn_id')::uuid))::boolean AS chat_gone,
    (NOT EXISTS (SELECT 1 FROM cowork_parties p
        WHERE p.org_grn = @org_grn::text AND p.grn = @bot_grn::text AND p.active))::boolean AS bot_gone,
    EXISTS (
        SELECT 1 FROM unnest(@people::text[]) AS w (who)
        WHERE NOT EXISTS (SELECT 1 FROM cowork_parties p
            WHERE p.org_grn = @org_grn::text AND p.grn = w.who AND p.active)
    )::boolean AS asker_gone;

-- name: SweepHanding :execrows
UPDATE connection_calls SET state = 'unclear', reason = 'no_answer', revision = revision + 1,
    ended_at = CASE WHEN NOT was_asked THEN now() END
WHERE state = 'handing' AND ended_at IS NULL AND handed_at < now() - @older::interval;

-- name: SweepWaiting :execrows
UPDATE connection_calls SET state = 'lapsed', revision = revision + 1, ended_at = now()
WHERE state = 'waiting' AND asked_at < now() - @older::interval;

-- name: SweepUnsettled :execrows
UPDATE connection_calls SET state = 'ended', revision = revision + 1, ended_at = now()
WHERE state IN ('failed', 'unclear') AND ended_at IS NULL AND asked_at < now() - @older::interval;

-- name: SweepContents :execrows
UPDATE connection_calls SET asked = NULL, answered = NULL, key_version = NULL
WHERE asked IS NOT NULL AND ended_at < now() - @older::interval;

-- What an organization's kept answers take of its storage: the sealed
-- bytes, until SweepContents empties them.
-- name: AnswerBytes :one
SELECT coalesce(sum(octet_length(answered)), 0)::bigint FROM connection_calls WHERE org_grn = @org_grn;

-- name: AddReadRecord :exec
INSERT INTO audit_connection_calls
    (call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, reason, provider, turn_id)
VALUES (@call_id, @org_grn, @bot_grn, @run_id,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = @run_id ORDER BY a.who_grn),
    @connection, @tool, true, @outcome, @reason, sqlc.narg('provider')::text, sqlc.narg('turn_id')::uuid);

-- A refused call, which has this record alone.
-- name: AddRefusedRecord :exec
INSERT INTO audit_connection_calls
    (call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, outcome, reason)
VALUES (@call_id, @org_grn, @bot_grn, @run_id,
    ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = @run_id ORDER BY a.who_grn),
    @connection, @tool, @reads, @outcome, @reason)
ON CONFLICT (call_id) DO NOTHING;

-- The bot's gift, held so that it is not taken while a call is written.
-- name: LockGift :one
SELECT value FROM connection_bots WHERE org_grn = @org_grn AND name = @name AND bot_grn = @bot_grn
FOR SHARE;

-- name: ListCallInboxOfBot :many
-- One's rows of the calls of one bot and of the notices of it, the
-- newest first, from after the place given. The link of each is the
-- bot.
SELECT i.id, i.of_id, i.of_type, i.notice, i.subject, i.at, i.read_at, i.done_at, i.later,
        i.link AS bot_grn,
        EXISTS (SELECT 1 FROM bots b WHERE b.org_grn = i.org_grn AND b.grn = i.link
            UNION ALL SELECT 1 FROM placed_bots b WHERE b.org_grn = i.org_grn AND b.grn = i.link
            UNION ALL SELECT 1 FROM registered_bots b
                WHERE b.org_grn = i.org_grn AND b.grn = i.link AND b.state = 'active') AS bot_there,
        i.started,
        EXISTS (SELECT 1 FROM connection_calls c JOIN bot_runs r ON r.id = c.run_id
            WHERE c.id = i.of_id AND r.outside) AS asked_outside
FROM inbox_rows i
WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.of_type IN ('call', 'connection_notice')
    AND i.link = @bot_grn
    AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
    AND (sqlc.narg('started')::boolean IS NULL OR i.started = sqlc.narg('started')::boolean)
    AND (sqlc.narg('after_at')::timestamptz IS NULL OR i.at < sqlc.narg('after_at')::timestamptz
        OR (i.at = sqlc.narg('after_at')::timestamptz AND i.id > sqlc.narg('after_id')::uuid))
ORDER BY i.at DESC, i.id
LIMIT @most;

-- name: ListCallInboxLatest :many
-- The latest per_bot rows of each of the bots one has such rows of, the
-- bot of the newest row first, from after the place given, which is that
-- of a bot's newest row.
WITH mine AS (
    SELECT i.id, i.of_id, i.of_type, i.notice, i.subject, i.at, i.read_at, i.done_at, i.later,
        i.link AS bot_grn,
        EXISTS (SELECT 1 FROM bots b WHERE b.org_grn = i.org_grn AND b.grn = i.link
            UNION ALL SELECT 1 FROM placed_bots b WHERE b.org_grn = i.org_grn AND b.grn = i.link
            UNION ALL SELECT 1 FROM registered_bots b
                WHERE b.org_grn = i.org_grn AND b.grn = i.link AND b.state = 'active') AS bot_there,
        i.started,
        EXISTS (SELECT 1 FROM connection_calls c JOIN bot_runs r ON r.id = c.run_id
            WHERE c.id = i.of_id AND r.outside) AS asked_outside
    FROM inbox_rows i
    WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.of_type IN ('call', 'connection_notice')
        AND (i.done_at IS NOT NULL) = @done::boolean AND (NOT @unread::boolean OR i.read_at IS NULL)
        AND (sqlc.narg('started')::boolean IS NULL OR i.started = sqlc.narg('started')::boolean)
), listed AS (
    SELECT newest.bot_grn FROM (
        SELECT DISTINCT ON (mine.bot_grn) mine.bot_grn, mine.at, mine.id FROM mine
        ORDER BY mine.bot_grn, mine.at DESC, mine.id
    ) newest
    WHERE sqlc.narg('after_at')::timestamptz IS NULL OR newest.at < sqlc.narg('after_at')::timestamptz
        OR (newest.at = sqlc.narg('after_at')::timestamptz AND newest.id > sqlc.narg('after_id')::uuid)
    ORDER BY newest.at DESC, newest.id
    LIMIT @most
)
SELECT ranked.id, ranked.of_id, ranked.of_type, ranked.notice, ranked.subject, ranked.at, ranked.read_at,
    ranked.done_at, ranked.later, ranked.bot_grn, ranked.bot_there, ranked.started, ranked.asked_outside
FROM (
    SELECT mine.*, row_number() OVER (PARTITION BY mine.bot_grn ORDER BY mine.at DESC, mine.id) AS nth
    FROM mine JOIN listed ON listed.bot_grn = mine.bot_grn
) ranked
WHERE ranked.nth <= @per_bot::bigint
ORDER BY ranked.at DESC, ranked.id;

-- name: ListOpenCallRows :many
-- One's rows of the calls that offer a press.
SELECT i.id, i.done_at, i.later, c.bot_grn FROM inbox_rows i
JOIN connection_calls c ON c.org_grn = i.org_grn AND c.id = i.of_id
WHERE i.owner_grn = @who AND i.org_grn = @org_grn::text AND i.of_type = 'call'
    AND c.was_asked AND c.state IN ('waiting', 'failed', 'unclear') AND c.ended_at IS NULL;

-- name: ListCallCards :many
-- The asked calls of one person's chats, the latest first: those of the
-- chat with one bot, or of all where bot_grn is empty.
SELECT c.id, t.message_id FROM connection_calls c
JOIN bot_chat_turns t ON t.id = c.turn_id
JOIN org_messages m ON m.id = t.message_id
WHERE c.org_grn = @org_grn AND m.sender_grn = @person_grn AND c.was_asked
    AND (@bot_grn::text = '' OR c.bot_grn = @bot_grn::text)
    AND (NOT @open_only::boolean
        OR (c.state IN ('waiting', 'handing', 'failed', 'unclear') AND c.ended_at IS NULL))
    AND (sqlc.narg('before_at')::timestamptz IS NULL
        OR (c.asked_at, c.id::text) < (sqlc.narg('before_at')::timestamptz, @before_id::text))
ORDER BY c.asked_at DESC, c.id DESC
LIMIT @most;

-- What each of ids read that answered: a call, a run, a chat turn, or a
-- message of a chat that a turn answered or was answered by. Each reads
-- with the runs it went on in place of and the earlier turns of its
-- conversation, by when each was handed to the bot: a turn of a wait
-- answers a message long gone by. A chat that is deleted takes its turns, and with them
-- what they read.
-- name: ListContentRead :many
WITH RECURSIVE keys AS (
    SELECT unnest(@ids::uuid[]) AS key
), seed AS (
    SELECT keys.key, keys.key AS run_id, NULL::uuid AS turn_id FROM keys
    UNION ALL
    SELECT k.key, a.run_id, a.turn_id FROM keys k
    JOIN audit_connection_calls a ON a.org_grn = @org_grn AND a.call_id = k.key
), chain AS (
    SELECT s.key, s.run_id, r.after_id, coalesce(s.turn_id, r.turn_id) AS turn_id FROM seed s
    LEFT JOIN bot_runs r ON r.org_grn = @org_grn AND r.id = s.run_id
    UNION
    -- The run before is the one it went on in place of, or whose calls
    -- it was begun for.
    SELECT c.key, r.id, r.after_id, r.turn_id FROM chain c
    CROSS JOIN LATERAL (
        SELECT c.after_id AS id
        UNION ALL
        SELECT asked.run_id FROM bot_run_rows w
        JOIN inbox_rows i ON i.id = w.row_id AND i.of_type = 'call'
        JOIN connection_calls asked ON asked.id = i.of_id
        WHERE w.run_id = c.run_id
    ) before
    JOIN bot_runs r ON r.org_grn = @org_grn AND r.id = before.id
), named AS (
    SELECT k.key, t.id, t.bot_grn, t.message_id, t.created_at FROM keys k
    JOIN bot_chat_turns t ON t.org_grn = @org_grn
        AND (t.id = k.key OR t.reply_id = k.key OR t.message_id = k.key AND t.kind <> 'wait')
    UNION
    SELECT c.key, t.id, t.bot_grn, t.message_id, t.created_at FROM chain c
    JOIN bot_chat_turns t ON t.org_grn = @org_grn AND t.id = c.turn_id
), talk AS (
    SELECT n.key, e.id AS turn_id FROM named n
    JOIN org_messages asked ON asked.id = n.message_id
    JOIN bot_chat_turns e ON e.org_grn = @org_grn AND e.bot_grn = n.bot_grn
    JOIN org_messages before ON before.id = e.message_id AND before.sender_grn = asked.sender_grn
    WHERE coalesce((SELECT max(r.begun_at) FROM bot_runs r WHERE r.turn_id = e.id), e.created_at)
        <= coalesce((SELECT max(r.begun_at) FROM bot_runs r WHERE r.turn_id = n.id), n.created_at)
), read AS (
    SELECT t.key, a.connection, a.provider FROM talk t
    JOIN audit_connection_calls a ON a.turn_id = t.turn_id AND a.outcome = 'done'
    WHERE a.org_grn = @org_grn
    UNION
    SELECT c.key, a.connection, a.provider FROM chain c
    JOIN audit_connection_calls a ON a.run_id = c.run_id AND a.outcome = 'done'
    WHERE a.org_grn = @org_grn
)
SELECT key::uuid AS key, connection, provider::text AS provider FROM read
WHERE provider = ANY(@providers::text[])
ORDER BY key, connection, provider;

-- What waits in a run that is stopped for who asked in it ends saying
-- so, and not as a stop a person pressed.
-- name: CancelCallsOfRunAskerGone :exec
UPDATE connection_calls SET revision = revision + 1, ended_at = now(), state = 'canceled', reason = 'asker_gone'
WHERE run_id = @run_id AND state = 'waiting' AND ended_at IS NULL;
