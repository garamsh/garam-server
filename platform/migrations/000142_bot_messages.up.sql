-- Chat is between a person and a bot, bots send each other messages,
-- and the message server marks where a sender stands (ADR-0321).
--
-- What this does to stored rows:
--   * agents gains contact_public, false for every agent, so no agent
--     is reachable from outside its organization until it is made
--     public.
--   * message_consents is emptied and dropped. Each delete passes the
--     table's own trigger first, which marks every organization whose
--     half stood, so a feed that is on delivers each without its
--     consents. policy_entity_state stops returning consent_ids.
--     policy_outbox_track keeps a branch for the table, which no row
--     reaches once it is gone.
--   * org_messages loses every message one member sent another and
--     every message a member sent a group: each becomes member mail
--     (org_mail, ADR-0282) under its own id, with its sending time, to
--     that member or to each member of the group other than the sender
--     who is a user still, its subject the first line of its text. A
--     reply that answered one of them answers nothing after it. The
--     messages bots sent or were sent stay.

ALTER TABLE agents ADD COLUMN contact_public boolean NOT NULL DEFAULT false;

-- message_consents is locked before policy_outbox, the order a writer
-- of a consent took (its row, then the mark its trigger writes).
LOCK TABLE message_consents IN ACCESS EXCLUSIVE MODE;

DELETE FROM message_consents;
DROP TABLE message_consents;

DROP FUNCTION policy_entity_state(text, text);
CREATE FUNCTION policy_entity_state(p_type text, p_id text)
RETURNS TABLE (org text, members text, parent_types text[], parent_ids text[],
               operations text[], agent text)
LANGUAGE sql STABLE AS $$
    WITH self AS (
        SELECT grn AS org, grn AS members FROM orgs
            WHERE p_type = 'Iam::Org' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM orgs
            WHERE p_type = 'Iam::OrgMembers' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM groups
            WHERE p_type = 'Iam::Team' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM projects
            WHERE p_type = 'Iam::Project' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM users
            WHERE p_type = 'Iam::User' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM agents
            WHERE p_type = 'Iam::Bot' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM operators
            WHERE p_type = 'Iam::Operator' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM installations
            WHERE p_type = 'Iam::Installation' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM instances
            WHERE p_type = 'Iam::Instance' AND grn = p_id
        UNION ALL
        SELECT g.org_grn, NULL FROM agent_supervisors v
            JOIN agents g ON g.grn = v.agent_grn
            WHERE p_type = 'Iam::Supervisor' AND v.grn = p_id
              AND v.ended_at IS NULL
        UNION ALL
        SELECT i.org_grn, NULL FROM bot_declarations d
            JOIN instances i ON i.grn = d.instance_grn
            WHERE p_type = 'Iam::Bot' AND d.id = split_part(p_id, '/', 4)
              AND p_id = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
              AND d.kind = 'Bot' AND NOT d.tombstoned
        UNION ALL
        SELECT org_grn, NULL FROM registered_bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id AND state = 'active'
    ), held (op) AS (
        SELECT o FROM operator_delegations d, unnest(d.operations) AS o
        WHERE p_type = 'Iam::Operator' AND d.operator_grn = p_id
          AND d.ended_at IS NULL
        UNION ALL
        SELECT f FROM installations n
            JOIN apps a ON a.grn = n.app_grn, unnest(a.fixed_policies) AS f
        WHERE p_type = 'Iam::Installation' AND n.grn = p_id
          AND n.revoked_at IS NULL
    ), holding (agent) AS (
        SELECT v.agent_grn FROM agent_supervisors v
            JOIN agent_assignments a
              ON a.agent_grn = v.agent_grn AND a.assignee_grn = v.grn
        WHERE p_type = 'Iam::Supervisor' AND v.grn = p_id
          AND v.ended_at IS NULL
    ), parents (ptype, pid) AS (
        SELECT 'Iam::Org', s.org FROM self s
            WHERE p_type IN ('Iam::Team', 'Iam::Project', 'Iam::Bot', 'Iam::Operator',
                             'Iam::Supervisor', 'Iam::Installation', 'Iam::Bot')
        UNION ALL
        SELECT 'Iam::OrgMembers', s.org FROM self s
            WHERE p_type IN ('Iam::Bot', 'Iam::Operator', 'Iam::Supervisor',
                             'Iam::Installation', 'Iam::Bot')
        UNION ALL
        SELECT 'Iam::Installation', i.installation_grn FROM instances i
            WHERE p_type = 'Iam::Instance' AND i.grn = p_id
        UNION ALL
        SELECT 'Iam::OrgMembers', m.org_grn FROM org_members m
            WHERE p_type = 'Iam::User' AND m.user_grn = p_id
        UNION ALL
        SELECT 'Iam::Team', m.group_grn FROM group_members m
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
    )
    SELECT s.org, s.members,
           COALESCE(array_agg(p.ptype ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           COALESCE(array_agg(p.pid ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C"),
           (SELECT w.agent FROM holding w)
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$$;

-- The member-to-member messages, and a member's to a group, move to
-- member mail once.
CREATE TEMPORARY TABLE moved_chat ON COMMIT DROP AS
SELECT id, org_grn, sender_grn, recipient_grn, to_group, body, sent_at
FROM org_messages
WHERE grn_service(sender_grn) = 'iam' AND grn_type(sender_grn) = 'user'
  AND (to_group OR (grn_service(recipient_grn) = 'iam' AND grn_type(recipient_grn) = 'user'));

INSERT INTO org_mail (id, org_grn, sender_grn, subject, body, sent_at)
SELECT id, org_grn, sender_grn,
       COALESCE(NULLIF(left(btrim(split_part(btrim(body, E' \t\r\n'), E'\n', 1), E' \t\r'), 200), ''),
                'Chat message'),
       body, sent_at
FROM moved_chat;

INSERT INTO org_mail_recipients (mail_id, user_grn, sent_at)
SELECT c.id, c.recipient_grn, c.sent_at FROM moved_chat c
WHERE NOT c.to_group AND EXISTS (SELECT 1 FROM users u WHERE u.grn = c.recipient_grn)
UNION
SELECT c.id, m.member_grn, c.sent_at FROM moved_chat c
    JOIN group_members m ON m.group_grn = c.recipient_grn
WHERE c.to_group AND m.member_grn <> c.sender_grn
  AND EXISTS (SELECT 1 FROM users u WHERE u.grn = m.member_grn);

DELETE FROM org_messages WHERE id IN (SELECT id FROM moved_chat);
