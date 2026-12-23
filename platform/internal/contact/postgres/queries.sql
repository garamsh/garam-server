-- name: ListPeople :many
SELECT m.user_grn, u.nickname, coalesce(i.about, '')::text AS intro, (m.suspended_at IS NOT NULL)::boolean AS stopped
FROM org_members m JOIN users u ON u.grn = m.user_grn
    LEFT JOIN contact_intros i ON i.org_grn = m.org_grn AND i.entry_grn = m.user_grn
WHERE m.org_grn = @org_grn AND (@every::boolean OR m.user_grn = ANY(@grns::text[]));

-- name: ListMembersBots :many
-- The bots members registered, each with the member who answers for it.
-- One is stopped with its owner, as principal_suspended has it, which
-- is joined here since asking it of each of thousands takes a second.
SELECT b.grn, b.name, b.owner_grn, u.nickname AS owner_name, coalesce(i.about, '')::text AS intro,
       (m.suspended_at IS NOT NULL OR s.bot_grn IS NOT NULL)::boolean AS stopped
FROM registered_bots b
    JOIN users u ON u.grn = b.owner_grn
    LEFT JOIN org_members m ON m.org_grn = b.org_grn AND m.user_grn = b.owner_grn
    LEFT JOIN bot_switch_offs s ON s.bot_grn = b.grn
    LEFT JOIN contact_intros i ON i.org_grn = b.org_grn
        AND i.entry_grn = replace(b.grn, '/iam/bot/reg-', '/iam/seat/')
WHERE b.org_grn = @org_grn AND b.state = 'active'
  AND (@every::boolean OR b.grn = ANY(@grns::text[]) OR b.owner_grn = @owner::text);

-- name: ListDeclaredBots :many
-- The bots declared on the organization's clusters, each with the role
-- its declaration gives it. They are named by their identifiers, which
-- a declaration is stored under.
SELECT p.grn, p.name, coalesce(d.object #>> '{spec,persona,role}', '')::text AS role,
       coalesce(i.about, '')::text AS intro,
       EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = p.grn)::boolean AS stopped
FROM placed_bots p JOIN bot_declarations d ON d.instance_grn = p.instance_grn AND d.id = p.id
    LEFT JOIN contact_intros i ON i.org_grn = p.org_grn AND i.entry_grn = p.grn
WHERE p.org_grn = @org_grn::text AND (@every::boolean OR p.id = ANY(@ids::text[]));

-- name: ListTeams :many
SELECT g.grn, g.name, coalesce(g.parent_grn, '')::text AS parent_grn, coalesce(i.about, '')::text AS about
FROM groups g LEFT JOIN contact_intros i ON i.org_grn = g.org_grn AND i.entry_grn = g.grn
WHERE g.org_grn = @org_grn;

-- name: ListMemberships :many
SELECT m.group_grn, m.member_grn
FROM group_members m JOIN groups g ON g.grn = m.group_grn
WHERE g.org_grn = @org_grn
  AND (@every::boolean OR m.group_grn = ANY(@teams::text[]) OR m.member_grn = ANY(@members::text[]));

-- name: ListExchanged :many
-- Whom who wrote mail to or had it from, and whom it is on a task with,
-- each with when last.
SELECT e.other::text AS other, max(e.at)::timestamptz AS at
FROM (
    SELECT coalesce(m.person_grn, m.from_bot_grn) AS other, m.created_at AS at
    FROM registered_bot_mail m WHERE m.bot_grn = @who::text AND m.created_at > @since
    UNION ALL
    SELECT m.bot_grn, m.created_at
    FROM registered_bot_mail m WHERE m.person_grn = @who AND m.created_at > @since
    UNION ALL
    SELECT m.bot_grn, m.created_at
    FROM registered_bot_mail m WHERE m.from_bot_grn = @who AND m.created_at > @since
    UNION ALL
    SELECT m.team_grn, m.created_at
    FROM team_mail m WHERE m.writer_grn = @who AND m.direction = 'in' AND m.org_grn = @org_grn::text AND m.created_at > @since
    UNION ALL
    SELECT o.who_grn, o.moved_at
    FROM cowork_task_people w
        JOIN cowork_task_people o ON o.node_id = w.node_id AND o.who_grn <> w.who_grn
        JOIN cowork_nodes n ON n.id = w.node_id
    WHERE w.who_grn = @who AND w.moved_at > @since AND n.org_grn = @org_grn::text
) e
GROUP BY e.other;

-- name: HoldMember :one
-- Each of the three holds that whoever is introduced is there, against
-- what would end them, until the introduction is written.
SELECT true::boolean AS there FROM org_members m
WHERE m.org_grn = @org_grn AND m.user_grn = @grn FOR SHARE;

-- name: HoldMembersBot :one
SELECT true::boolean AS there FROM registered_bots b
WHERE b.org_grn = @org_grn AND b.grn = @grn AND b.state = 'active' FOR SHARE;

-- name: HoldDeclaredBot :one
SELECT true::boolean AS there FROM bot_declarations d JOIN instances n ON n.grn = d.instance_grn
WHERE n.org_grn = @org_grn AND d.id = @id AND d.kind = 'Bot' AND NOT d.tombstoned FOR SHARE OF d;

-- name: PutIntro :exec
INSERT INTO contact_intros (org_grn, entry_grn, about, written_by, written_at)
VALUES (@org_grn, @entry_grn, @about, @written_by, now())
ON CONFLICT (org_grn, entry_grn) DO UPDATE SET
    about = EXCLUDED.about, written_by = EXCLUDED.written_by, written_at = EXCLUDED.written_at;

-- name: DeleteIntro :exec
DELETE FROM contact_intros WHERE org_grn = @org_grn AND entry_grn = @entry_grn;
