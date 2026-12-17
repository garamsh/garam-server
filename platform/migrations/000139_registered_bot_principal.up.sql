-- A personal bot registered with an organization is a principal of
-- that organization as the organization's own bots are (ADR-0309): an
-- `Iam::Bot` in its `Iam::OrgMembers` beside its `Iam::Org`, under the
-- teams and projects it is a member of, so the roles those carry and
-- the organization's permits and forbids decide what it may do. Only an
-- active registration has a state; a requested, invited or ended one is
-- deleted from the service.
--
-- When a registration ends, or its row goes with its owner's
-- membership, the bot's group and project memberships go in the same
-- transaction, as a person's go when they leave (RemoveMember).
--
-- What this does to stored rows: group_members and project_members
-- lose the rows of a bot whose registration is ended, which grant
-- nothing once the bot has no state. registered_bots is read and not
-- written, and policy_outbox keeps every mark. A feed that is already
-- on marks each active registered bot, below.

-- registered_bots is locked before policy_outbox, the order a writer of
-- it takes (its row, then the mark its trigger writes) and `garam
-- policy-feed start` takes (postgres.go lockSources).
LOCK TABLE registered_bots IN SHARE MODE;

CREATE OR REPLACE FUNCTION policy_entity_state(p_type text, p_id text)
RETURNS TABLE (org text, members text, parent_types text[], parent_ids text[],
               consent_ids text[], operations text[], agent text)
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
    ), consents (other) AS (
        SELECT CASE WHEN m.org_a = p_id THEN m.org_b ELSE m.org_a END
        FROM message_consents m
        WHERE p_type = 'Iam::Org'
          AND ((m.org_a = p_id AND m.a_consented_at IS NOT NULL)
            OR (m.org_b = p_id AND m.b_consented_at IS NOT NULL))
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
           CASE WHEN p_type = 'Iam::Org' THEN
               ARRAY(SELECT c.other FROM consents c ORDER BY c.other)
           ELSE '{}'::text[] END,
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C"),
           (SELECT w.agent FROM holding w)
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$$;

-- A registration that ends, or whose row goes, takes the bot's group
-- and project memberships with it. Those deletes mark the bot through
-- group_members' and project_members' own triggers. The function holds
-- no EXCEPTION block: a mark written under a subtransaction is one
-- policyfeed's raisedMarks misses (ADR-0165).
CREATE FUNCTION registered_bot_memberships_end() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    DELETE FROM group_members WHERE member_grn = OLD.grn;
    DELETE FROM project_members WHERE member_grn = OLD.grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER registered_bot_memberships_ended
    AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW
    WHEN (NEW.state = 'ended' AND OLD.state <> 'ended')
    EXECUTE FUNCTION registered_bot_memberships_end();

CREATE TRIGGER registered_bot_memberships_deleted
    AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION registered_bot_memberships_end();

-- The bot's entity changes when its registration becomes active, stops
-- being active, or goes.
CREATE FUNCTION policy_outbox_track_registered_bot() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::Bot', OLD.grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_registered_bots
    AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW
    WHEN ((NEW.state = 'active') <> (OLD.state = 'active'))
    EXECUTE FUNCTION policy_outbox_track_registered_bot();

CREATE TRIGGER policy_outbox_registered_bots_deleted
    AFTER DELETE ON registered_bots
    FOR EACH ROW
    WHEN (OLD.state = 'active')
    EXECUTE FUNCTION policy_outbox_track_registered_bot();

-- A registration that ended before this migration ran gives its
-- memberships up here, as one that ends after it does.
DELETE FROM group_members
WHERE member_grn IN (SELECT grn FROM registered_bots WHERE state = 'ended');
DELETE FROM project_members
WHERE member_grn IN (SELECT grn FROM registered_bots WHERE state = 'ended');

INSERT INTO policy_outbox (entity_type, entity_id)
SELECT 'Iam::Bot', grn FROM registered_bots
WHERE state = 'active' AND (SELECT enabled FROM policy_feed)
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1;
