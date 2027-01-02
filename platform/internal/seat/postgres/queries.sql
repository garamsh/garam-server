-- name: HoldSeat :one
SELECT * FROM bot_seats WHERE org_grn = @org_grn AND grn = @grn FOR UPDATE;

-- name: HoldRequest :one
SELECT q.* FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn
WHERE q.id = @id AND s.org_grn = @org_grn
FOR UPDATE;

-- name: HoldMember :one
-- Whether a member may take a step, held against a suspension until the
-- step is taken.
SELECT (suspended_at IS NOT NULL)::boolean AS suspended FROM org_members
WHERE org_grn = @org_grn AND user_grn = @user_grn
FOR SHARE;

-- name: CountSeats :one
-- The seats of the organization, or those that are members' applications
-- still.
SELECT count(*) FROM bot_seats WHERE org_grn = @org_grn AND provisional = @provisional;

-- name: AddressTaken :one
-- An address stays its seat's after the seat is deleted. The identifier
-- of a bot registered before its seat was made is its seat's.
SELECT (EXISTS (SELECT 1 FROM bot_seats s WHERE s.grn = @grn)
     OR EXISTS (SELECT 1 FROM bot_seat_moves m WHERE m.seat_grn = @grn)
     OR EXISTS (SELECT 1 FROM bot_identifiers i WHERE i.grn = replace(@grn, '/iam/seat/', '/iam/bot/reg-')))::boolean AS taken;

-- name: InsertSeat :exec
INSERT INTO bot_seats (grn, org_grn, state, version, keeper_grn, instructions_shown, provisional)
VALUES (@grn, @org_grn, @state, 1, sqlc.narg('keeper_grn'), @instructions_shown, @provisional);

-- name: InsertTerms :exec
INSERT INTO bot_seat_terms (seat_grn, version, name, job, instructions, instructions_sealed, key_version, written_by, by_member)
VALUES (@seat_grn, @version, @name, @job, @instructions, sqlc.narg('instructions_sealed'), @key_version, @written_by, @by_member);

-- name: Terms :one
SELECT * FROM bot_seat_terms WHERE seat_grn = @seat_grn AND version = @version;

-- name: CountTeams :one
SELECT count(*) FROM groups WHERE org_grn = @org_grn AND grn = ANY(@teams::text[]);

-- name: ClearTeams :many
-- Takes a seat out of every team but those named.
DELETE FROM bot_seat_teams WHERE seat_grn = @seat_grn AND NOT group_grn = ANY(@teams::text[])
RETURNING group_grn;

-- name: PutTeams :many
INSERT INTO bot_seat_teams (seat_grn, group_grn)
SELECT @seat_grn::text, unnest(@teams::text[])
ON CONFLICT DO NOTHING
RETURNING group_grn;

-- name: PutIntro :exec
INSERT INTO contact_intros (org_grn, entry_grn, about, written_by, written_at)
VALUES (@org_grn, @seat_grn, @about, @written_by, now())
ON CONFLICT (org_grn, entry_grn) DO UPDATE SET
    about = EXCLUDED.about, written_by = EXCLUDED.written_by, written_at = EXCLUDED.written_at;

-- name: DeleteIntro :exec
DELETE FROM contact_intros WHERE org_grn = @org_grn AND entry_grn = @seat_grn;

-- name: SetKeeper :exec
UPDATE bot_seats SET keeper_grn = @keeper_grn WHERE grn = @grn;

-- name: SetShown :exec
UPDATE bot_seats SET instructions_shown = @instructions_shown WHERE grn = @grn;

-- name: SetState :exec
UPDATE bot_seats SET state = @state WHERE grn = @grn;

-- name: AgreeTo :exec
-- An application the organization approved: its seat stays from now on,
-- and is answered for by who approved where nobody was.
UPDATE bot_seats SET state = 'asked', provisional = false, keeper_grn = COALESCE(keeper_grn, @keeper_grn) WHERE grn = @grn;

-- name: Fill :exec
UPDATE bot_seats SET state = 'filled', bot_grn = @bot_grn, accepted_version = version, pc_id = @pc_id, pc_name = @pc_name, filled_at = now()
WHERE grn = @grn;

-- name: Empty :exec
UPDATE bot_seats SET state = 'open', bot_grn = NULL, accepted_version = NULL, declined_version = NULL,
    pc_id = NULL, pc_name = NULL, filled_at = NULL
WHERE grn = @grn;

-- name: SetVersion :exec
UPDATE bot_seats SET version = @version, declined_version = NULL WHERE grn = @grn;

-- name: MoveRequestTo :exec
UPDATE bot_seat_requests SET version = @version WHERE seat_grn = @seat_grn AND ended_at IS NULL;

-- name: AcceptTerms :exec
UPDATE bot_seats SET accepted_version = version, declined_version = NULL WHERE grn = @grn;

-- name: DeclineTerms :exec
UPDATE bot_seats SET declined_version = version WHERE grn = @grn;

-- name: SetPC :exec
UPDATE bot_seats SET pc_id = @pc_id, pc_name = @pc_name WHERE grn = @grn;

-- name: DeleteSeat :exec
DELETE FROM bot_seats WHERE grn = @grn;

-- name: OpenRequest :one
INSERT INTO bot_seat_requests (seat_grn, began, member_grn, version, by_grn, bot_grn)
VALUES (@seat_grn, @began, @member_grn, @version, sqlc.narg('by_grn'), sqlc.narg('bot_grn'))
RETURNING id;

-- name: EndRequest :exec
UPDATE bot_seat_requests SET ended_at = now(), ended_as = @ended_as WHERE id = @id;

-- name: RecordAcceptance :exec
UPDATE bot_seat_requests SET bot_grn = @bot_grn, pc_id = @pc_id WHERE id = @id;

-- name: LiveRequestBot :one
-- The registration a live application of before is.
SELECT bot_grn FROM bot_seat_requests WHERE seat_grn = @seat_grn AND ended_at IS NULL;

-- name: LeftSeat :one
SELECT EXISTS (SELECT 1 FROM registered_bots WHERE grn = @bot_grn AND seat_grn = @seat_grn::text AND state = 'ended')::boolean AS has_left;

-- name: OwnerOf :one
SELECT owner_grn FROM registered_bots WHERE grn = @grn;

-- name: Move :exec
INSERT INTO bot_seat_moves (seat_grn, org_grn, what, by_grn, about_grn, version, request_id, bot_grn)
VALUES (@seat_grn, @org_grn, @what, @by_grn, sqlc.narg('about_grn'), sqlc.narg('version'), sqlc.narg('request_id'), sqlc.narg('bot_grn'));

-- name: Seats :many
-- One seat by its address, or a page of an organization's by name. The
-- instructions are left out: a page of them is megabytes.
SELECT sqlc.embed(s), t.name, t.job, t.written_at, i.about, k.user_grn AS keeper_grn, ku.nickname AS keeper_name,
       b.name AS bot_name, b.owner_grn, bu.nickname AS owner_name, b.isolation, b.engine, b.company, b.model, b.ai_told_at,
       q.id AS request_id, q.began, q.member_grn, qu.nickname AS member_name, q.version AS request_version, q.made_at
FROM bot_seats s
    JOIN bot_seat_terms t ON t.seat_grn = s.grn AND t.version = s.version
    LEFT JOIN contact_intros i ON i.org_grn = s.org_grn AND i.entry_grn = s.grn
    LEFT JOIN org_members k ON k.org_grn = s.org_grn AND k.user_grn = s.keeper_grn
    LEFT JOIN users ku ON ku.grn = k.user_grn
    LEFT JOIN registered_bots b ON b.grn = s.bot_grn
    LEFT JOIN users bu ON bu.grn = b.owner_grn
    LEFT JOIN bot_seat_requests q ON q.seat_grn = s.grn AND q.ended_at IS NULL
    LEFT JOIN users qu ON qu.grn = q.member_grn
WHERE s.org_grn = @org_grn
  AND (sqlc.narg('grn')::text IS NULL OR s.grn = sqlc.narg('grn'))
  AND (@after_grn::text = '' OR (t.name, s.grn) > (@after_name::text, @after_grn))
ORDER BY t.name, s.grn
LIMIT @max;

-- name: TeamsOfSeats :many
-- Each team a seat or the bot in it is in.
SELECT a.seat_grn, g.grn, g.name, bool_or(a.of_seat)::boolean AS of_seat, bool_or(NOT a.of_seat)::boolean AS of_bot
FROM (SELECT t.seat_grn, t.group_grn, true AS of_seat FROM bot_seat_teams t WHERE t.seat_grn = ANY(@seats::text[])
      UNION ALL
      SELECT s.grn, m.group_grn, false FROM bot_seats s JOIN group_members m ON m.member_grn = s.bot_grn
      WHERE s.grn = ANY(@seats::text[])) a
    JOIN groups g ON g.grn = a.group_grn
GROUP BY a.seat_grn, g.grn, g.name
ORDER BY g.name, g.grn;

-- name: Mine :many
-- What waits on a person, their bots in seats and those that left one,
-- or the one of these whose identifier is named. A bot that left is read
-- from its registration, since its seat may be gone.
WITH mine AS (
    SELECT q.id, CASE q.began WHEN 'member' THEN 'applied' ELSE 'asked' END AS state, q.made_at AS at,
           q.seat_grn, s.org_grn, NULL::text AS bot_grn
    FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn
    WHERE q.member_grn = @member_grn AND q.ended_at IS NULL
    UNION ALL
    SELECT b.grn, 'filled', s.filled_at, s.grn, s.org_grn, b.grn
    FROM registered_bots b JOIN bot_seats s ON s.bot_grn = b.grn
    WHERE b.owner_grn = @member_grn
    UNION ALL
    SELECT b.grn, 'removed', b.ended_at, b.seat_grn, b.org_grn, b.grn
    FROM registered_bots b
    WHERE b.owner_grn = @member_grn AND b.state = 'ended' AND b.decided_at IS NOT NULL
), page AS (
    SELECT * FROM mine
    WHERE (sqlc.narg('id')::text IS NULL OR mine.id = sqlc.narg('id'))
      AND (sqlc.narg('before')::timestamptz IS NULL OR (mine.at, mine.id) < (sqlc.narg('before')::timestamptz, @before_id::text))
    ORDER BY mine.at DESC, mine.id DESC
    LIMIT @max
)
SELECT p.id::text AS id, p.state::text AS state, p.at::timestamptz AS at, p.seat_grn::text AS seat_grn, p.org_grn::text AS org_grn, o.name AS org_name,
       s.version, s.instructions_shown, s.declined_version, s.pc_id, s.pc_name, s.filled_at,
       t.name, t.job, t.instructions, t.instructions_sealed, t.sealed_for, t.key_version, t.written_by, t.written_at,
       k.user_grn AS keeper_grn, ku.nickname AS keeper_name,
       b.grn AS bot_grn, b.name AS bot_name, b.job AS bot_job, b.soul, b.soul_sealed, b.key_version AS soul_key_version, b.soul_version, b.decided_at,
       bt.written_at AS accepted_at,
       q.version AS request_version, qu.nickname AS member_name
FROM page p
    JOIN orgs o ON o.grn = p.org_grn
    LEFT JOIN bot_seats s ON s.grn = p.seat_grn
    LEFT JOIN bot_seat_terms t ON t.seat_grn = s.grn AND t.version = s.version
    LEFT JOIN org_members k ON k.org_grn = s.org_grn AND k.user_grn = s.keeper_grn
    LEFT JOIN users ku ON ku.grn = k.user_grn
    LEFT JOIN registered_bots b ON b.grn = p.bot_grn
    LEFT JOIN bot_seat_terms bt ON bt.seat_grn = p.seat_grn AND bt.version = b.soul_version
    LEFT JOIN bot_seat_requests q ON q.id = p.id
    LEFT JOIN users qu ON qu.grn = q.member_grn
ORDER BY p.at DESC, p.id DESC;

-- name: Rights :many
-- What the next bot of a seat may be given, or what was confirmed with
-- the requests named and left out. `there` says whether it is still
-- something that can be given, and `name` what it is called, but for a
-- page, whose title is sealed.
SELECT r.seat_grn::text AS seat_grn, r.id::text AS id, r.kind::text AS kind, r.resource::text AS resource, r.role::text AS role,
       coalesce(g.name, p.name, o.name, '')::text AS name,
       (r.kind = 'policy' OR coalesce(g.grn, p.grn, o.grn, c.name, n.id::text) IS NOT NULL)::boolean AS there
FROM (SELECT l.seat_grn, l.id, l.kind, l.resource, l.role FROM bot_seat_rights l WHERE l.seat_grn = @list_of::text
      UNION ALL
      SELECT q.seat_grn, x.right_id, x.kind, x.resource, x.role
      FROM bot_seats s JOIN bot_seat_requests q ON q.seat_grn = s.grn AND q.bot_grn = s.bot_grn AND q.ended_as = 'accepted'
          JOIN bot_seat_request_rights x ON x.request_id = q.id AND x.left_out
      WHERE s.grn = ANY(@left_out_of::text[])
      UNION ALL
      SELECT q.seat_grn, x.right_id, x.kind, x.resource, x.role
      FROM bot_seat_requests q JOIN bot_seat_request_rights x ON x.request_id = q.id
      WHERE q.id = @confirmed_with::text) r
    LEFT JOIN groups g ON r.kind IN ('team', 'role') AND g.grn = r.resource AND g.org_grn = @org_grn
    LEFT JOIN projects p ON r.kind IN ('project', 'role') AND p.grn = r.resource AND p.org_grn = @org_grn
    LEFT JOIN orgs o ON r.kind = 'role' AND o.grn = r.resource AND o.grn = @org_grn
    LEFT JOIN connections c ON r.kind = 'app_connection' AND c.org_grn = @org_grn AND c.name = r.resource
    LEFT JOIN cowork_nodes n ON r.kind = 'page' AND n.org_grn = @org_grn AND n.id::text = r.resource AND n.trashed_at IS NULL
ORDER BY r.kind, 6, r.resource, r.role;

-- name: UnreadBot :one
SELECT coalesce(unread_bot, '')::text AS bot FROM bot_seats WHERE org_grn = @org_grn AND grn = @grn;

-- name: ReadBot :execrows
-- That the policies naming the bot that left are on the list now.
UPDATE bot_seats SET unread_bot = NULL WHERE grn = @grn AND unread_bot = @bot::text;

-- name: DropRolesOfBot :exec
DELETE FROM bot_seat_rights WHERE seat_grn = @seat_grn AND from_bot AND kind IN ('role', 'policy');

-- name: PutRight :one
INSERT INTO bot_seat_rights (seat_grn, kind, resource, role, from_bot)
VALUES (@seat_grn, @kind, @resource, @role, @from_bot)
ON CONFLICT (seat_grn, kind, resource, role) DO UPDATE SET from_bot = bot_seat_rights.from_bot AND EXCLUDED.from_bot
RETURNING id;

-- name: DropRight :exec
DELETE FROM bot_seat_rights WHERE seat_grn = @seat_grn AND id = @id;

-- name: DropConfirmed :exec
-- What an administrator takes off the list is given with no request
-- that waits either.
DELETE FROM bot_seat_request_rights x USING bot_seat_requests q
WHERE q.id = x.request_id AND q.seat_grn = @seat_grn AND q.ended_at IS NULL AND x.right_id = @right_id;

-- name: Confirm :exec
INSERT INTO bot_seat_request_rights (request_id, right_id, kind, resource, role)
SELECT @request_id::text, r.id, r.kind, r.resource, r.role FROM bot_seat_rights r
WHERE r.seat_grn = @seat_grn AND r.id = ANY(@ids::text[]);

-- name: LeaveOut :exec
UPDATE bot_seat_request_rights SET left_out = true WHERE request_id = @request_id AND right_id = @right_id;

-- name: GiveTeam :execrows
INSERT INTO group_members (group_grn, member_grn)
SELECT g.grn, @bot_grn::text FROM groups g WHERE g.org_grn = @org_grn AND g.grn = @grn
ON CONFLICT DO NOTHING;

-- name: GiveProject :execrows
INSERT INTO project_members (project_grn, member_grn)
SELECT p.grn, @bot_grn::text FROM projects p WHERE p.org_grn = @org_grn AND p.grn = @grn
ON CONFLICT DO NOTHING;

-- Held until the transaction ends, by the same key as a person's giving
-- (connection queries.sql LockBotConnections).
-- name: LockBotConnections :exec
SELECT pg_advisory_xact_lock(hashtextextended('connection_bots ' || @bot_grn::text, 0));

-- Whether the bot was given, by another connection, the service of the
-- one named, which is of one of providers by another way.
-- name: HoldsSameService :one
SELECT EXISTS (SELECT 1 FROM connection_bots g
    JOIN connections c ON c.org_grn = g.org_grn AND c.name = g.name
    WHERE g.org_grn = @org_grn AND g.bot_grn = @bot_grn AND g.name <> @name::text
      AND c.provider = ANY(@providers::text[]))::boolean;

-- name: ConnectionProvider :one
SELECT provider FROM connections WHERE org_grn = @org_grn AND name = @name;

-- name: GiveConnection :execrows
INSERT INTO connection_allowed_bots (org_grn, name, bot_grn)
SELECT c.org_grn, c.name, @bot_grn::text FROM connections c WHERE c.org_grn = @org_grn AND c.name = @name
ON CONFLICT DO NOTHING;

-- name: GiveBotConnection :exec
INSERT INTO connection_bots (org_grn, name, bot_grn, value)
SELECT c.org_grn, c.name, @bot_grn::text,
    coalesce((SELECT r.value FROM bot_seat_rights r
              WHERE r.seat_grn = @seat_grn AND r.kind = 'app_connection' AND r.resource = c.name), 'allow')
FROM connections c WHERE c.org_grn = @org_grn AND c.name = @name
ON CONFLICT DO NOTHING;

-- name: GiveRole :exec
INSERT INTO bot_seat_roles (policy_id, request_id, right_id, org_grn, bot_grn, resource, role, by_grn)
VALUES (@policy_id, @request_id, @right_id, @org_grn, @bot_grn, @resource, @role, @by_grn);

-- name: RolesDue :many
-- The roles of a bot, or those anybody waits for since before a time,
-- that the policy service is still to be told.
SELECT policy_id, org_grn, bot_grn, resource, role, by_grn FROM bot_seat_roles
WHERE (@bot_grn::text = '' OR bot_grn = @bot_grn) AND made_at <= @before
ORDER BY made_at, policy_id
LIMIT @max;

-- name: RoleTold :one
DELETE FROM bot_seat_roles WHERE policy_id = @policy_id RETURNING request_id, right_id;

-- name: InSeat :one
SELECT EXISTS (SELECT 1 FROM registered_bots WHERE grn = @grn AND state = 'active')::boolean AS seated;

-- name: Waiting :many
-- What waits for the next bot of each seat.
SELECT s.grn AS seat_grn, count(m.id) AS messages, min(m.created_at)::timestamptz AS since
FROM bot_seats s LEFT JOIN bot_seat_mail m ON m.seat_grn = s.grn
WHERE s.grn = ANY(@seats::text[])
GROUP BY s.grn;

-- name: BotsOf :many
-- Every bot that is or was in each of seats, one that is gone too.
SELECT DISTINCT m.seat_grn, m.bot_grn::text AS bot_grn FROM bot_seat_moves m
WHERE m.seat_grn = ANY(@seats::text[]) AND m.bot_grn IS NOT NULL
ORDER BY 1, 2;

-- name: DropTaskMoves :exec
DELETE FROM bot_seat_task_moves WHERE seat_grn = @seat_grn;

-- name: GiveTasksBack :exec
-- Has the tasks of a seat that is deleted go back to who gave them.
INSERT INTO bot_seat_task_moves (seat_grn, org_grn, by_grn) VALUES (@seat_grn, @org_grn, @by_grn);

-- name: TakeTasks :one
-- Holds the seat whose tasks have waited longest to be moved. What took
-- them before finds its id no more.
UPDATE bot_seat_task_moves m SET id = gen_random_uuid(), due_at = now() + @hold::interval
WHERE m.seat_grn = (SELECT d.seat_grn FROM bot_seat_task_moves d WHERE d.due_at <= now()
                    ORDER BY d.due_at, d.seat_grn LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: TasksAgain :many
SELECT l.page FROM bot_seat_task_left l WHERE l.seat_grn = @seat_grn AND l.again ORDER BY l.page;

-- name: TaskPast :one
UPDATE bot_seat_task_moves SET after_page = CASE WHEN walked THEN after_page ELSE @page END, due_at = now() + @hold::interval, passed_at = now()
WHERE id = @id
RETURNING after_page;

-- name: PutTaskLeft :exec
INSERT INTO bot_seat_task_left (seat_grn, page, giver_grn, again)
VALUES (@seat_grn, @page, sqlc.narg('giver_grn'), @again)
ON CONFLICT (seat_grn, page) DO UPDATE SET giver_grn = EXCLUDED.giver_grn, again = EXCLUDED.again;

-- name: DropTaskLeft :exec
DELETE FROM bot_seat_task_left WHERE seat_grn = @seat_grn AND page = @page;

-- name: HoldTaskMoves :one
SELECT seat_grn FROM bot_seat_task_moves WHERE id = @id FOR UPDATE;

-- name: TasksToTell :many
-- Whom to tell which pages: each member named, for a member's bot its
-- owner, and the administrators where the organization is named, each
-- while they are not suspended. No bot has mail from a seat's address
-- (bot_seat_mail_undelivered).
SELECT m.user_grn, array_agg(l.page::text ORDER BY l.page)::text[] AS pages
FROM bot_seat_task_left l
    LEFT JOIN registered_bots b ON b.grn = l.giver_grn AND b.org_grn = @org_grn
    JOIN org_members m ON m.org_grn = @org_grn AND m.suspended_at IS NULL
        AND (m.user_grn = coalesce(b.owner_grn, l.giver_grn)
            OR l.giver_grn = @org_grn AND m.role IN ('owner', 'admin'))
WHERE l.seat_grn = @seat_grn AND NOT l.again
GROUP BY m.user_grn
ORDER BY m.user_grn;

-- name: TellMember :exec
-- Mail to a member from the address of a seat, one that is deleted too.
INSERT INTO registered_bot_mail (id, bot_grn, person_grn, direction, body, body_sealed, key_version)
VALUES (@id, @seat_grn, @who, 'out', @body, @body_sealed, @key_version);

-- name: Undelivered :many
-- What waits at a seat with whom to tell that it came to nobody: who
-- wrote it, and for a member's bot, which is named, its owner while they
-- are a member and not suspended. For a bot the organization runs nobody
-- is, as no bot has mail from a seat's address.
SELECT m.id, m.body, m.body_sealed, m.key_version, coalesce(m.person_grn, o.user_grn)::text AS who, coalesce(b.name, '')::text AS bot
FROM bot_seat_mail m
    LEFT JOIN registered_bots b ON b.grn = m.from_bot_grn AND b.org_grn = @org_grn
    LEFT JOIN org_members o ON o.org_grn = b.org_grn AND o.user_grn = b.owner_grn AND o.suspended_at IS NULL
WHERE m.seat_grn = @seat_grn AND (m.person_grn IS NOT NULL OR o.user_grn IS NOT NULL)
ORDER BY m.created_at;

-- name: DropMail :exec
DELETE FROM bot_seat_mail WHERE seat_grn = @seat_grn;

-- name: TasksTold :exec
DELETE FROM bot_seat_task_left WHERE seat_grn = @seat_grn AND NOT again;

-- name: TasksLater :execrows
-- Has the pages that failed looked at again, later each time and within
-- an hour, until they were looked at max times.
UPDATE bot_seat_task_moves m SET walked = true, tries = m.tries + 1, passed_at = now(),
    due_at = now() + least(interval '1 minute' * power(2, least(m.tries, 6)), interval '1 hour')
WHERE m.id = @id AND m.tries + 1 < @max::integer
    AND EXISTS (SELECT 1 FROM bot_seat_task_left l WHERE l.seat_grn = m.seat_grn AND l.again);

-- name: TasksMoved :exec
DELETE FROM bot_seat_task_moves WHERE id = @id;

-- name: Writers :many
-- Who wrote what waits at each seat, whoever has waited longest first.
SELECT w.seat_grn, w.who::text AS who, cowork_name(w.who)::text AS name FROM (
    SELECT f.*, row_number() OVER (PARTITION BY f.seat_grn ORDER BY f.since, f.who) AS place FROM (
        SELECT m.seat_grn, coalesce(m.person_grn, m.from_bot_grn) AS who, min(m.created_at) AS since
        FROM bot_seat_mail m WHERE m.seat_grn = ANY(@seats::text[]) GROUP BY 1, 2) f) w
WHERE w.place <= @max::bigint
ORDER BY w.seat_grn, w.place;

-- name: SeatForMail :one
-- Holds who is in a seat until the mail for it is stored.
SELECT coalesce(bot_grn, '')::text AS bot FROM bot_seats WHERE org_grn = @org_grn AND grn = @grn FOR SHARE;

-- name: CountMail :one
SELECT count(*) FROM bot_seat_mail WHERE seat_grn = @seat_grn;

-- name: PutMail :one
INSERT INTO bot_seat_mail (id, seat_grn, person_grn, from_bot_grn, body, body_sealed, key_version)
VALUES (@id, @seat_grn, sqlc.narg('person_grn'), sqlc.narg('from_bot_grn'), @body, @body_sealed, @key_version)
RETURNING created_at;

-- name: MailOf :many
-- What a person or a bot wrote that waits at an organization's seats.
SELECT m.id, m.seat_grn, m.body, m.body_sealed, m.key_version, m.created_at FROM bot_seat_mail m JOIN bot_seats s ON s.grn = m.seat_grn
WHERE s.org_grn = @org_grn
  AND (m.person_grn = @writer::text OR m.from_bot_grn = @writer)
  AND (sqlc.narg('after')::timestamptz IS NULL OR (m.created_at, m.id) > (sqlc.narg('after')::timestamptz, @after_id::text))
ORDER BY m.created_at, m.id
LIMIT @max;

-- name: TakeMail :execrows
DELETE FROM bot_seat_mail WHERE id = @id AND seat_grn = @seat_grn AND coalesce(person_grn, from_bot_grn) = @writer::text;

-- name: MailGiven :one
-- Whether a bot of the seat has been given the piece the writer wrote.
SELECT EXISTS (SELECT 1 FROM registered_bot_mail m JOIN registered_bots b ON b.grn = m.bot_grn
    WHERE m.id = @id AND b.seat_grn = @seat_grn::text AND coalesce(m.person_grn, m.from_bot_grn) = @writer::text)::boolean AS given;

-- name: SeatOfRequest :one
SELECT q.seat_grn FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn WHERE q.id = @id AND s.org_grn = @org_grn;

-- name: DeclinedToTell :many
-- Who answers for a seat, its keeper or, where they administer the
-- organization no more, its owners, with the names of the member who
-- declined and of the seat. A member who declines what they asked
-- themself is told nothing.
SELECT m.user_grn, u.nickname, t.name AS seat
FROM bot_seats s
    JOIN bot_seat_terms t ON t.seat_grn = s.grn AND t.version = s.version
    JOIN users u ON u.grn = @member_grn
    JOIN org_members m ON m.org_grn = s.org_grn
        AND CASE WHEN EXISTS (SELECT 1 FROM org_members k WHERE k.org_grn = s.org_grn AND k.user_grn = s.keeper_grn
                          AND k.role IN ('owner', 'admin') AND k.suspended_at IS NULL)
                 THEN m.user_grn = s.keeper_grn ELSE m.role = 'owner' END
WHERE s.grn = @seat_grn AND m.user_grn <> u.grn;

-- name: Confirmer :one
-- Who confirmed what goes with a request of the member's that waits.
SELECT q.seat_grn, coalesce(q.by_grn, '')::text AS by_grn FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn
WHERE q.id = @id AND s.org_grn = @org_grn AND q.member_grn = @member_grn;

-- What an organization's own file has of these tables, a page at a time:
-- each row as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).
-- name: ExportSeats :many
-- The PC a seat's bot is on is its member's own, and is not said.
SELECT s.grn AS key, json_strip_nulls(json_build_object('id', s.grn, 'state', s.state, 'version', s.version, 'keeper', s.keeper_grn,
    'instructionsShown', s.instructions_shown, 'provisional', s.provisional, 'bot', s.bot_grn, 'acceptedVersion', s.accepted_version,
    'declinedVersion', s.declined_version, 'filledAt', s.filled_at, 'createdAt', s.created_at,
    'teams', ARRAY(SELECT t.group_grn FROM bot_seat_teams t WHERE t.seat_grn = s.grn ORDER BY t.group_grn),
    'rights', (SELECT coalesce(json_agg(json_build_object('kind', r.kind, 'on', r.resource, 'role', r.role, 'fromBot', r.from_bot) ORDER BY r.id), '[]')
        FROM bot_seat_rights r WHERE r.seat_grn = s.grn))) AS value
FROM bot_seats s
WHERE s.org_grn = @org_grn AND s.grn > @after::text
ORDER BY s.grn LIMIT @most;

-- name: ExportSeatTerms :many
-- Every version of the terms of the seats named, without the
-- instructions in its value.
SELECT t.seat_grn, t.version, t.instructions, t.instructions_sealed, t.sealed_for, t.key_version,
    json_build_object('version', t.version, 'name', t.name, 'job', t.job,
        'writtenBy', t.written_by, 'byMember', t.by_member, 'writtenAt', t.written_at) AS value
FROM bot_seat_terms t
WHERE t.seat_grn = ANY (@seats::text[])
ORDER BY t.seat_grn, t.version;

-- name: ExportSeatRoles :many
SELECT r.policy_id AS key, json_build_object('id', r.policy_id, 'bot', r.bot_grn, 'on', r.resource, 'role', r.role,
    'by', r.by_grn, 'madeAt', r.made_at) AS value
FROM bot_seat_roles r
WHERE r.org_grn = @org_grn AND r.policy_id > @after::text
ORDER BY r.policy_id LIMIT @most;

-- name: ExportSeatMoves :many
SELECT m.id::text AS key, json_strip_nulls(json_build_object('id', m.id, 'at', m.at, 'seat', m.seat_grn, 'what', m.what, 'by', m.by_grn,
    'about', m.about_grn, 'version', m.version, 'bot', m.bot_grn)) AS value
FROM bot_seat_moves m
WHERE m.org_grn = @org_grn AND m.id > coalesce(nullif(@after::text, ''), '0')::bigint
ORDER BY m.id LIMIT @most;

-- name: LeftAt :many
-- What one writer left at one empty seat, the latest first.
SELECT * FROM bot_seat_mail
WHERE seat_grn = @seat_grn AND person_grn = @writer::text
  AND (sqlc.narg('before')::timestamptz IS NULL OR (created_at, id) < (sqlc.narg('before')::timestamptz, @before_id::text))
ORDER BY created_at DESC, id DESC
LIMIT @max;

-- name: LatestLeft :many
SELECT seat_grn, max(created_at)::timestamptz AS at FROM bot_seat_mail
WHERE person_grn = @writer::text AND starts_with(seat_grn, @prefix::text)
GROUP BY seat_grn;
