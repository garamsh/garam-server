-- A team is given a role on its organization or a project of it
-- (ADR-0363). group_grants holds each grant, and the outbox gains one
-- mark kind for it, `Iam::TeamLink`, whose id is the team's GRN and the
-- resource's with a space between them; policy_team_link_state answers
-- the role the pair holds.
--
-- A registered bot is fed with a team or a project as a parent only
-- while its owner is in that team or project, so no role a team or a
-- project gives lifts a person's bot above its owner (ADR-0363
-- decision 6). A registration that is not active is
-- in no team already: adding one is refused and ending one removes its
-- memberships (migration 000139). A user joining or leaving a team
-- marks their registered bots in it, and a user joining or leaving a
-- project does the same, so the bot's parents follow.
--
-- What this does to stored rows: policy_outbox keeps every mark and its
-- two CHECKs only widen. group_members, project_members and
-- registered_bots are read and not written. A feed that is already on
-- marks each registered bot in a team or project, so its parents are
-- delivered again under the new rule.

-- The two tables are locked before policy_outbox, the order a writer of
-- them takes (its row, then the mark its trigger writes) and `garam
-- policy-feed start` takes (postgres.go lockSources).
LOCK TABLE group_members, project_members, registered_bots IN SHARE MODE;

CREATE TABLE group_grants (
    group_grn    text NOT NULL REFERENCES groups (grn) ON DELETE CASCADE,
    -- The team's organization or a project of it; the store admits no
    -- other.
    resource_grn text NOT NULL,
    -- Set for a grant on a project, so deleting the project deletes
    -- the grant.
    project_grn  text REFERENCES projects (grn) ON DELETE CASCADE
                      CHECK (project_grn IS NULL OR project_grn = resource_grn),
    role         text NOT NULL CHECK (role IN ('admin', 'member')),
    granted_by   text NOT NULL,
    granted_at   timestamptz NOT NULL,
    PRIMARY KEY (group_grn, resource_grn)
);

CREATE INDEX group_grants_project ON group_grants (project_grn)
    WHERE project_grn IS NOT NULL;

ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_entity_type_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_entity_type_check
    CHECK (entity_type IN ('Iam::Org', 'Iam::OrgMembers', 'Iam::Team', 'Iam::Project',
                           'Iam::User', 'Iam::Bot', 'Iam::Operator', 'Iam::RoleLink',
                           'Iam::ScopedRoleLink', 'Iam::Supervisor', 'Iam::Installation',
                           'Iam::Instance', 'Iam::BotLink', 'Iam::TeamLink'));

ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_set_aside_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_set_aside_check CHECK (
    (set_aside_code IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_reason IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_at IS NULL
         OR entity_type IN ('Iam::RoleLink', 'Iam::ScopedRoleLink', 'Iam::BotLink',
                            'Iam::TeamLink')));

-- The role a team holds on a resource, or no row where it holds none or
-- the team, the project or the grant is gone.
CREATE FUNCTION policy_team_link_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT role FROM group_grants
    WHERE group_grn = split_part(p_id, ' ', 1)
      AND resource_grn = split_part(p_id, ' ', 2)
$$;

CREATE FUNCTION policy_outbox_track_team_link() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row group_grants%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::TeamLink', v_row.group_grn || ' ' || v_row.resource_grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_group_grants
    AFTER INSERT OR DELETE OR UPDATE OF role ON group_grants
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_team_link();

-- A user joining or leaving a team marks each of their registered bots
-- in it, whose parents read the owner's membership. A project's own
-- trigger does the same below.
CREATE FUNCTION policy_outbox_track_owner_team() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row group_members%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Bot', r.grn)
    FROM registered_bots r
        JOIN group_members b ON b.member_grn = r.grn AND b.group_grn = v_row.group_grn
    WHERE r.owner_grn = v_row.member_grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_group_member_owners
    AFTER INSERT OR DELETE ON group_members
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_owner_team();

-- A user joining or leaving a project marks each of their registered
-- bots in it.
CREATE FUNCTION policy_outbox_track_owner_project() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row project_members%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Bot', r.grn)
    FROM registered_bots r
        JOIN project_members b ON b.member_grn = r.grn AND b.project_grn = v_row.project_grn
    WHERE r.owner_grn = v_row.member_grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_project_member_owners
    AFTER INSERT OR DELETE ON project_members
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_owner_project();

-- policy_entity_state feeds a registered bot's team or project only
-- while its owner is in it, on top of what migration 000176 holds back
-- from a suspended member.
DROP FUNCTION policy_entity_state(text, text);
CREATE FUNCTION policy_entity_state(p_type text, p_id text)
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
              AND NOT EXISTS (
                  SELECT 1 FROM registered_bots r
                  WHERE r.grn = p_id
                    AND NOT EXISTS (
                        SELECT 1 FROM group_members o
                        WHERE o.group_grn = m.group_grn
                          AND o.member_grn = r.owner_grn))
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            JOIN projects pr ON pr.grn = m.project_grn
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
              AND NOT principal_suspended(pr.org_grn, p_id)
              AND NOT EXISTS (
                  SELECT 1 FROM registered_bots r
                  WHERE r.grn = p_id
                    AND NOT EXISTS (
                        SELECT 1 FROM project_members o
                        WHERE o.project_grn = m.project_grn
                          AND o.member_grn = r.owner_grn))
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


-- A feed that is already on: each registered bot in a team or a project
-- is marked, so its parents are delivered under the rule above.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT DISTINCT 'Iam::Bot', r.grn
FROM registered_bots r
WHERE (SELECT enabled FROM policy_feed)
  AND (EXISTS (SELECT 1 FROM group_members m WHERE m.member_grn = r.grn)
       OR EXISTS (SELECT 1 FROM project_members m WHERE m.member_grn = r.grn))
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1;
