-- A member can be suspended (ADR-0366): org_members gains the time they
-- were, and a suspended member holds no access in the organization
-- while keeping their role, their teams and projects and the bots they
-- registered, so resuming gives all of it back.
--
-- Access reaches the policy service three ways, and each stops for a
-- suspended member: the member's role link (policy_role_link_state),
-- the Iam::OrgMembers parent of the user and the teams and projects of
-- that organization the user or a bot they registered belongs to
-- (policy_entity_state), and the worker and owner links of a bot a
-- suspended member registered (policy_bot_link_state). Each is
-- recomputed from the row, so the same function answers resuming.
--
-- What this does to stored rows: org_members gains a nullable column,
-- and no existing member is suspended. policy_outbox is read and
-- written only by the trigger below.

ALTER TABLE org_members ADD COLUMN suspended_at timestamptz;

-- principal_suspended says whether a member of the organization, or a
-- bot a member registered there, acts for a suspended member.
CREATE FUNCTION principal_suspended(p_org text, p_principal text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM org_members m
        WHERE m.org_grn = p_org AND m.suspended_at IS NOT NULL
          AND (m.user_grn = p_principal
               OR EXISTS (SELECT 1 FROM registered_bots b
                          WHERE b.grn = p_principal AND b.org_grn = p_org
                            AND b.owner_grn = m.user_grn)))
$$;

CREATE OR REPLACE FUNCTION policy_role_link_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT m.role FROM org_members m
    WHERE m.org_grn = split_part(p_id, ' ', 1)
      AND m.user_grn = split_part(p_id, ' ', 2)
      AND m.suspended_at IS NULL
$$;

CREATE OR REPLACE FUNCTION policy_entity_state(p_type text, p_id text)
 RETURNS TABLE(org text, members text, parent_types text[], parent_ids text[], operations text[])
 LANGUAGE sql
 STABLE
AS $function$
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
        SELECT org_grn, NULL FROM bots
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
        SELECT i.org_grn, NULL FROM bot_declarations d
            JOIN instances i ON i.grn = d.instance_grn
            WHERE p_type = 'Iam::Bot' AND d.id = split_part(p_id, '/', 4)
              AND p_id = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
              AND d.kind = 'Bot' AND NOT d.tombstoned
        UNION ALL
        SELECT org_grn, NULL FROM registered_bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id
    ), held (op) AS (
        SELECT o FROM operator_delegations d, unnest(d.operations) AS o
        WHERE p_type = 'Iam::Operator' AND d.operator_grn = p_id
          AND d.ended_at IS NULL
        UNION ALL
        SELECT f FROM installations n
            JOIN apps a ON a.grn = n.app_grn, unnest(a.fixed_policies) AS f
        WHERE p_type = 'Iam::Installation' AND n.grn = p_id
          AND n.revoked_at IS NULL
    ), parents (ptype, pid) AS (
        SELECT 'Iam::Org', s.org FROM self s
            WHERE p_type IN ('Iam::Team', 'Iam::Project', 'Iam::Bot', 'Iam::Operator',
                             'Iam::Installation')
        UNION ALL
        SELECT 'Iam::OrgMembers', s.org FROM self s
            WHERE p_type IN ('Iam::Bot', 'Iam::Operator', 'Iam::Installation')
              AND NOT principal_suspended(s.org, p_id)
        UNION ALL
        SELECT 'Iam::Installation', i.installation_grn FROM instances i
            WHERE p_type = 'Iam::Instance' AND i.grn = p_id
        UNION ALL
        SELECT 'Iam::OrgMembers', m.org_grn FROM org_members m
            WHERE p_type = 'Iam::User' AND m.user_grn = p_id
              AND m.suspended_at IS NULL
        UNION ALL
        SELECT 'Iam::Team', m.group_grn FROM group_members m
            JOIN groups g ON g.grn = m.group_grn
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
              AND NOT principal_suspended(g.org_grn, p_id)
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            JOIN projects pr ON pr.grn = m.project_grn
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
              AND NOT principal_suspended(pr.org_grn, p_id)
    )
    SELECT s.org, s.members,
           COALESCE(array_agg(p.ptype ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           COALESCE(array_agg(p.pid ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C")
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$function$;

-- A bot a suspended member registered is not live, and its registrant
-- holds no owner link on it, until they are resumed.
CREATE OR REPLACE FUNCTION policy_bot_link_state(p_id text) RETURNS TABLE (worker boolean, owner text)
LANGUAGE sql STABLE AS $$
    SELECT
        EXISTS (SELECT 1 FROM bots WHERE grn = p_id)
        OR EXISTS (
            SELECT 1 FROM bot_declarations d
                JOIN instances i ON i.grn = d.instance_grn
            WHERE d.id = split_part(p_id, '/', 4)
              AND p_id = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
              AND d.kind = 'Bot' AND NOT d.tombstoned)
        OR EXISTS (SELECT 1 FROM registered_bots r
                   WHERE r.grn = p_id AND r.state = 'active'
                     AND NOT principal_suspended(r.org_grn, p_id)),
        (SELECT r.owner_grn FROM registered_bots r
         WHERE r.grn = p_id AND NOT principal_suspended(r.org_grn, p_id))
$$;

-- Suspending or resuming a member marks what that changes: their role
-- link, their entity, and each bot they registered in the organization
-- with its links. A mark that is already there only has its generation
-- raised.
CREATE FUNCTION policy_outbox_track_suspension() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_bot text;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::RoleLink', NEW.org_grn || ' ' || NEW.user_grn);
    PERFORM policy_outbox_mark('Iam::User', NEW.user_grn);
    FOR v_bot IN
        SELECT grn FROM registered_bots
        WHERE org_grn = NEW.org_grn AND owner_grn = NEW.user_grn
    LOOP
        PERFORM policy_outbox_mark('Iam::Bot', v_bot);
        PERFORM policy_outbox_mark('Iam::BotLink', v_bot);
    END LOOP;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_org_members_suspension
    AFTER UPDATE OF suspended_at ON org_members
    FOR EACH ROW
    WHEN (OLD.suspended_at IS DISTINCT FROM NEW.suspended_at)
    EXECUTE FUNCTION policy_outbox_track_suspension();
