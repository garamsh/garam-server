-- Access to a page is no longer decided by the policy service (ADR-0373):
-- the page's entities, the mark kind and what delivers it go, the
-- default role and the listing flag go with their columns, and a share
-- of the roles view and manage, or to a team, goes back to what the
-- earlier model holds: a manage share is an edit share, and a share to a
-- team is deleted. A page shared only to those listed and a view share
-- are not turned into what the earlier model has, which would open the
-- page or widen the share: either one stops the down with an error, and
-- the pages are opened, or the shares set to comment, by those who own
-- them first. The permits and forbids
-- the policy service holds stay there until it is rebuilt from the
-- platform, as a member's link stays under migration 000075's down.

LOCK TABLE cowork_nodes, cowork_shares, orgs IN SHARE MODE;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM cowork_nodes WHERE listed_only) THEN
        RAISE EXCEPTION 'a page is shared only to those listed: the earlier model has no such page, and going back would open it to the organization';
    END IF;
    IF EXISTS (SELECT 1 FROM cowork_shares WHERE role = 'view') THEN
        RAISE EXCEPTION 'a page is shared with the role view: the earlier model has none, and going back would widen it to comment';
    END IF;
END
$$;

DELETE FROM policy_outbox
WHERE entity_type IN ('Iam::Document', 'Iam::Listing', 'Iam::DocumentAccess');

DROP TRIGGER cowork_keep_a_manager ON org_members;
DROP FUNCTION cowork_keep_a_manager();

DROP TRIGGER policy_outbox_org_default ON orgs;
DROP FUNCTION policy_outbox_track_org_default();
DROP TRIGGER policy_outbox_cowork_shares ON cowork_shares;
DROP FUNCTION policy_outbox_track_cowork_share();
DROP TRIGGER policy_outbox_cowork_nodes ON cowork_nodes;
DROP FUNCTION policy_outbox_track_cowork_node();
DROP TRIGGER policy_outbox_refused_restriction ON policy_outbox;
DROP FUNCTION policy_outbox_track_refused_restriction();
DROP FUNCTION policy_outbox_mark_subtree(uuid);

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

DROP FUNCTION policy_document_default_state(text);
DROP FUNCTION policy_document_restrict_state(text);
DROP FUNCTION policy_document_share_state(text);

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

DROP FUNCTION policy_document_shut(uuid);
DROP FUNCTION cowork_shares_an_org(text, text);
DROP FUNCTION cowork_reach(uuid);
DROP FUNCTION cowork_managers(uuid);
DROP FUNCTION cowork_list_rank(uuid, text);
DROP FUNCTION cowork_role_rank(text);
DROP FUNCTION cowork_document_id(text);
DROP FUNCTION cowork_listing_grn(text, uuid, text);
DROP FUNCTION cowork_document_grn(text, uuid);

DELETE FROM cowork_shares WHERE split_part(recipient_grn, '/', 3) NOT IN ('user', 'bot');
UPDATE cowork_shares SET role = 'edit' WHERE role = 'manage';

ALTER TABLE cowork_shares DROP CONSTRAINT cowork_shares_role_check;
ALTER TABLE cowork_shares ADD CONSTRAINT cowork_shares_role_check CHECK (role IN ('comment', 'edit'));

ALTER TABLE cowork_publications DROP COLUMN restricted;
ALTER TABLE cowork_nodes DROP COLUMN listed_only;
ALTER TABLE orgs DROP COLUMN cowork_default_role;
