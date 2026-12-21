-- A member is no longer suspended: the links and parents the policy
-- service holds for a suspended member stay as the last delivery left
-- them until the next mark of each, and a feed that starts again marks
-- every member (docs/architecture/authz.md §Role links).
-- The two events the log gained are removed with the column they record.
CREATE OR REPLACE FUNCTION audit_member_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO audit_change_events (org_grn, subject_grn, change, role_after)
        VALUES (NEW.org_grn, NEW.user_grn, 'member_added', NEW.role);
    ELSIF TG_OP = 'UPDATE' THEN
        IF NEW.role IS DISTINCT FROM OLD.role THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after)
            VALUES (NEW.org_grn, NEW.user_grn, 'member_role_changed', OLD.role, NEW.role);
        END IF;
    ELSE
        INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before)
        SELECT OLD.org_grn, OLD.user_grn, 'member_removed', OLD.role
        WHERE EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn);
    END IF;
    RETURN NULL;
END
$$;

DELETE FROM audit_change_events WHERE change IN ('member_suspended', 'member_resumed');
ALTER TABLE audit_change_events
    DROP CONSTRAINT audit_change_events_change,
    DROP CONSTRAINT audit_change_events_roles;
ALTER TABLE audit_change_events
    ADD CONSTRAINT audit_change_events_change CHECK (
        change IN ('org_created', 'member_added', 'member_removed', 'member_role_changed')
    ),
    ADD CONSTRAINT audit_change_events_roles CHECK (
        (change = 'org_created' AND role_before IS NULL AND role_after IS NULL)
        OR (change = 'member_added' AND role_before IS NULL AND role_after IS NOT NULL)
        OR (change = 'member_removed' AND role_before IS NOT NULL AND role_after IS NULL)
        OR (change = 'member_role_changed' AND role_before IS NOT NULL AND role_after IS NOT NULL)
    );

DROP TRIGGER policy_outbox_org_members_suspension ON org_members;

DROP FUNCTION policy_outbox_track_suspension();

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
        OR EXISTS (SELECT 1 FROM registered_bots WHERE grn = p_id AND state = 'active'),
        (SELECT owner_grn FROM registered_bots WHERE grn = p_id)
$$;

CREATE OR REPLACE FUNCTION policy_role_link_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT m.role FROM org_members m
    WHERE m.org_grn = split_part(p_id, ' ', 1)
      AND m.user_grn = split_part(p_id, ' ', 2)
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
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C")
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$function$;

DROP FUNCTION principal_suspended(text, text);

ALTER TABLE org_members DROP COLUMN suspended_at;
