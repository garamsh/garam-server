-- cowork and codehub become platform apps, installed automatically in
-- every organization, and the service principals of 000073 and 000074
-- go (ADR-0192 decisions 3 and 4, #2085).
--
-- Three settings join an app's record, written by the platform alone:
-- automatic installation, whether an installation introspects the
-- tokens of its own audience, and the fixed policies each installation
-- holds, as the action names whose system permit the policy service
-- reads off the installation's entity (policy_entity_state, below). An
-- installation also gains revoked_at, which only a server command sets.
--
-- What this does to stored rows: it adds the two apps and an
-- installation of each to every organization, as
-- `grn:<org>/iam/installation/<slug>` where the principal was
-- `grn:<org>/iam/service/<slug>`, and drops service_principals. A
-- principal held no state beyond its existence, so the installation is
-- its whole replacement: the key sets the deployment's service keys
-- file names under `cowork` and `codehub` are the apps' keys, and an
-- assertion naming the old GRN finds no record. The jtis a principal
-- spent stay in operator_assertions and clear by their expiry. An
-- organization whose GRN is still the five-segment form 000069 left
-- unrewritten gets none, as 000073 gave it none.
ALTER TABLE apps
    ADD COLUMN automatic_install boolean NOT NULL DEFAULT false,
    ADD COLUMN introspects_own   boolean NOT NULL DEFAULT false,
    ADD COLUMN fixed_policies    text[]  NOT NULL DEFAULT '{}';

ALTER TABLE installations ADD COLUMN revoked_at timestamptz;

-- cowork reaches the three operations ADR-0129 decision 5 names and
-- holds the system permit of iam:message.send; its issuer audience is
-- the policy service's. codehub is both an audience and an app, so it
-- introspects the tokens issued for `codehub`.
INSERT INTO apps (grn, slug, org_grn, name, description, visibility, requested_actions,
                  requests_bot_hosting, instances, delivery, machine_operations,
                  issuer_audiences, automatic_install, introspects_own, fixed_policies)
VALUES ('grn:root/iam/app/cowork', 'cowork', NULL, 'cowork',
        'Workspaces for people and agents: channels, pages, tasks and messages.',
        'public', '{}', false, 'none', 'pull',
        ARRAY['GET /identity', 'POST /messages', 'GET /messages/{message}'],
        ARRAY['policy'], true, false, ARRAY['iam:message.send']),
       ('grn:root/iam/app/codehub', 'codehub', NULL, 'codehub',
        'Repositories for people and agents.',
        'public', '{}', false, 'none', 'pull',
        '{}', ARRAY['policy'], true, true, '{}');

-- Every organization that exists holds each automatically installed
-- app over the whole of it, as the principals were held.
INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
SELECT 'grn:' || grn_id(o.grn) || '/iam/installation/' || a.slug, o.grn, a.grn,
       'organization', 'grn:root/iam/app/' || a.slug, now()
FROM orgs AS o CROSS JOIN apps AS a
WHERE a.automatic_install AND grn_id(o.grn) <> '';

DROP TABLE service_principals;

-- A revoked installation is marked as a created or deleted one is, so
-- the policy service stops reading the permit off it.
CREATE TRIGGER policy_outbox_installations_revoked
    AFTER UPDATE OF revoked_at
    ON installations
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();

-- An installation holds the fixed policies its app names, until it is
-- revoked. They are fed as the operations an Operator's delegation is
-- (policy_entity_state's `operations`), so the policy service's
-- system permit reads the same attribute off either.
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
            WHERE p_type = 'Iam::Agent' AND grn = p_id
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
            WHERE p_type IN ('Iam::Team', 'Iam::Project', 'Iam::Agent', 'Iam::Operator',
                             'Iam::Supervisor', 'Iam::Installation')
        UNION ALL
        SELECT 'Iam::OrgMembers', s.org FROM self s
            WHERE p_type IN ('Iam::Agent', 'Iam::Operator', 'Iam::Supervisor',
                             'Iam::Installation')
        UNION ALL
        SELECT 'Iam::Installation', i.installation_grn FROM instances i
            WHERE p_type = 'Iam::Instance' AND i.grn = p_id
        UNION ALL
        SELECT 'Iam::OrgMembers', m.org_grn FROM org_members m
            WHERE p_type = 'Iam::User' AND m.user_grn = p_id
        UNION ALL
        SELECT 'Iam::Team', m.group_grn FROM group_members m
            WHERE p_type IN ('Iam::User', 'Iam::Agent') AND m.member_grn = p_id
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            WHERE p_type IN ('Iam::User', 'Iam::Agent') AND m.member_grn = p_id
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
