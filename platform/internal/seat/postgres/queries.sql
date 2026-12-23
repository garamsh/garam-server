-- name: LockOrg :exec
-- LockPages in internal/org: every step on a seat holds it first.
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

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
INSERT INTO bot_seat_terms (seat_grn, version, name, job, instructions, written_by, by_member)
VALUES (@seat_grn, @version, @name, @job, @instructions, @written_by, @by_member);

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
       t.name, t.job, t.instructions, t.written_by, t.written_at,
       k.user_grn AS keeper_grn, ku.nickname AS keeper_name,
       b.grn AS bot_grn, b.name AS bot_name, b.job AS bot_job, b.soul, b.soul_version, b.decided_at,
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
