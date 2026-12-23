-- name: ListPeople :many
SELECT m.user_grn, u.nickname, (m.suspended_at IS NOT NULL)::boolean AS stopped
FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND (@every::boolean OR m.user_grn = ANY(@grns::text[]));

-- name: ListMembersBots :many
-- The bots members registered, each with the member who answers for it.
-- One is stopped with its owner, as principal_suspended has it, which is
-- joined here since asking it of each of thousands takes a second.
SELECT b.grn, b.name, b.owner_grn, u.nickname AS owner_name,
       (m.suspended_at IS NOT NULL OR s.bot_grn IS NOT NULL)::boolean AS stopped
FROM registered_bots b
    JOIN users u ON u.grn = b.owner_grn
    LEFT JOIN org_members m ON m.org_grn = b.org_grn AND m.user_grn = b.owner_grn
    LEFT JOIN bot_switch_offs s ON s.bot_grn = b.grn
WHERE b.org_grn = @org_grn AND b.state = 'active'
  AND (@every::boolean OR b.grn = ANY(@grns::text[]) OR b.owner_grn = @owner::text);

-- name: ListDeclaredBots :many
-- The bots declared on the organization's clusters, each with the role
-- its declaration gives it. They are named by their identifiers, which a
-- declaration is stored under.
SELECT p.grn, p.name, coalesce(d.object #>> '{spec,persona,role}', '')::text AS role,
       EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = p.grn)::boolean AS stopped
FROM placed_bots p JOIN bot_declarations d ON d.instance_grn = p.instance_grn AND d.id = p.id
WHERE p.org_grn = @org_grn::text AND (@every::boolean OR p.id = ANY(@ids::text[]));

-- name: ListTeams :many
SELECT grn, name, coalesce(parent_grn, '')::text AS parent_grn FROM groups WHERE org_grn = @org_grn;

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
    SELECT o.who_grn, o.moved_at
    FROM cowork_task_people w
        JOIN cowork_task_people o ON o.node_id = w.node_id AND o.who_grn <> w.who_grn
        JOIN cowork_nodes n ON n.id = w.node_id
    WHERE w.who_grn = @who AND w.moved_at > @since AND n.org_grn = @org_grn::text
) e
GROUP BY e.other;
