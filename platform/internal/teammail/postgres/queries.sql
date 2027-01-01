-- name: LockShared :exec
-- LockPages in internal/org in its shared form: who receives a team's
-- mail is as it is read until the transaction ends.
SELECT pg_advisory_xact_lock_shared(hashtextextended(@org_grn::text, 0));

-- name: ListPlaces :many
-- Every team, where it stands, and its contact where that one can
-- receive now, with whom a member's bot answers to.
SELECT g.grn, g.name, coalesce(g.parent_grn, '')::text AS parent_grn,
       coalesce(g.contact_grn, '')::text AS contact_grn, coalesce(b.owner_grn, '')::text AS contact_owner,
       coalesce(b.grn, '')::text AS contact_bot
FROM (
    SELECT o.grn, o.org_grn, o.name, o.parent_grn,
           CASE WHEN o.contact_grn IS NOT NULL AND team_contact_receives(o.grn, o.contact_grn) THEN o.contact_grn END AS contact_grn
    FROM groups o WHERE o.org_grn = @org_grn
) g LEFT JOIN registered_bots b ON b.org_grn = g.org_grn AND b.seat_grn = g.contact_grn AND b.state = 'active';

-- name: ListAdmins :many
SELECT user_grn FROM org_members
WHERE org_grn = @org_grn AND role IN ('owner', 'admin') AND suspended_at IS NULL
ORDER BY user_grn;

-- name: LockTeam :exec
-- One writes to a team at a time, so what waits is counted as it is
-- until the transaction ends. Taken after LockShared by all who take
-- both.
SELECT pg_advisory_xact_lock(hashtextextended('team_mail/' || @team_grn::text, 0));

-- name: CountWaiting :one
SELECT count(*)::bigint AS at_team, count(*) FILTER (WHERE writer_grn = @writer_grn::text)::bigint AS of_writer
FROM team_mail WHERE team_grn = @team_grn AND direction = 'in' AND answered_at IS NULL;

-- name: IsAnswerTo :one
SELECT EXISTS (
    SELECT 1 FROM team_mail
    WHERE id = @id AND org_grn = @org_grn AND team_grn = @team_grn AND direction = 'out' AND for_grn = @writer_grn::text
);

-- name: InsertPiece :one
INSERT INTO team_mail (id, org_grn, team_grn, team_name, direction, writer_grn, body, body_sealed, key_version, in_reply_to, received, via_grn, via_contact)
SELECT @id::text, g.org_grn, g.grn, g.name, 'in', @writer_grn::text, @body, @body_sealed, @key_version, sqlc.narg('in_reply_to'), @received::text,
       sqlc.narg('via_grn'), sqlc.narg('via_contact')
FROM groups g WHERE g.grn = @team_grn AND g.org_grn = @org_grn
RETURNING id;

-- name: ListWaiting :many
SELECT * FROM team_mail_read m
WHERE m.id IN (
    SELECT w.id FROM team_mail w
    WHERE w.org_grn = @org_grn AND w.direction = 'in' AND w.answered_at IS NULL
      AND (sqlc.narg('after')::timestamptz IS NULL OR (w.created_at, w.id) > (sqlc.narg('after')::timestamptz, @after_id::text))
      AND (@every::boolean OR w.team_grn = ANY(@teams::text[]) OR w.via_contact = @via::text)
    ORDER BY w.created_at, w.id LIMIT @max
)
ORDER BY m.created_at, m.id;

-- name: ListBodies :many
SELECT id, body, body_sealed, key_version, coalesce(outside, true)::boolean AS outside FROM team_mail WHERE org_grn = @org_grn AND id = ANY(@ids::text[]);

-- name: GetPiece :one
SELECT sqlc.embed(m), b.body, b.body_sealed, b.key_version, coalesce(b.outside, true)::boolean AS outside FROM team_mail_read m JOIN team_mail b ON b.id = m.id
WHERE m.id = @id AND m.org_grn = @org_grn AND m.direction = 'in';

-- name: LockPiece :one
SELECT id FROM team_mail WHERE id = @id AND org_grn = @org_grn AND direction = 'in' FOR UPDATE;

-- name: HoldPiece :exec
-- Whoever holds it already took it when they did.
UPDATE team_mail SET holder_grn = @holder::text, held_at = now()
WHERE id = @id AND holder_grn IS DISTINCT FROM @holder::text;

-- name: InsertAnswer :one
INSERT INTO team_mail (id, org_grn, team_grn, team_name, direction, writer_grn, for_grn, body, body_sealed, key_version, in_reply_to)
SELECT @id::text, m.org_grn, m.team_grn, coalesce(g.name, m.team_name), 'out', @writer_grn::text, m.writer_grn, @body, @body_sealed, @key_version, m.id
FROM team_mail m LEFT JOIN groups g ON g.grn = m.team_grn
WHERE m.id = @piece
RETURNING id;

-- name: MarkAnswered :exec
UPDATE team_mail SET answered_at = now() WHERE id = @id;

-- name: GetAnswer :one
SELECT sqlc.embed(m), b.body, b.body_sealed, b.key_version, coalesce(b.outside, true)::boolean AS outside FROM team_mail_read m JOIN team_mail b ON b.id = m.id
WHERE m.id = @id AND m.direction = 'out';

-- name: ListReplies :many
SELECT sqlc.embed(m), b.body, b.body_sealed, b.key_version, coalesce(b.outside, true)::boolean AS outside FROM team_mail_read m JOIN team_mail b ON b.id = m.id
WHERE m.id IN (
    SELECT o.id FROM team_mail o
    WHERE o.for_grn = @person_grn::text AND o.direction = 'out'
      AND (o.created_at < @before OR (o.created_at = @before AND o.id > @after_id::text))
      AND EXISTS (SELECT 1 FROM org_members s WHERE s.org_grn = o.org_grn AND s.user_grn = o.for_grn AND s.suspended_at IS NULL)
    ORDER BY o.created_at DESC, o.id LIMIT @max
)
ORDER BY m.created_at DESC, m.id;

-- name: ListAnswersWaiting :many
SELECT sqlc.embed(m), b.body, b.body_sealed, b.key_version, coalesce(b.outside, true)::boolean AS outside FROM team_mail_read m JOIN team_mail b ON b.id = m.id
WHERE m.id IN (
    SELECT o.id FROM team_mail o
    WHERE o.for_grn = @bot_grn::text AND o.direction = 'out' AND o.org_grn = @org_grn AND o.taken_at IS NULL
      AND (sqlc.narg('after')::timestamptz IS NULL OR (o.created_at, o.id) > (sqlc.narg('after')::timestamptz, @after_id::text))
    ORDER BY o.created_at, o.id LIMIT @max
)
ORDER BY m.created_at, m.id;

-- name: TakeAnswer :one
UPDATE team_mail SET taken_at = coalesce(taken_at, now())
WHERE id = @id AND org_grn = @org_grn AND direction = 'out' AND for_grn = @bot_grn::text
RETURNING id;

-- name: Address :one
SELECT coalesce((SELECT b.seat_grn FROM registered_bots b WHERE b.grn = @bot_grn::text), @bot_grn::text)::text AS address;
