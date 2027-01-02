-- In the model of before, a list above a page bounds its list, and a
-- share above it reaches it. A page whose scope is more or other than
-- that cannot be said there, so the way down stops at it: it is made to
-- follow, or its list cut, first. Who wrote a page under a listed one
-- reads it no more.
SET LOCAL lock_timeout = '5s';
LOCK TABLE cowork_nodes, cowork_shares IN ACCESS EXCLUSIVE MODE;
LOCK TABLE group_members, registered_bots IN SHARE MODE;
DO $$
DECLARE
    v_page uuid;
BEGIN
    WITH RECURSIVE up AS (
        SELECT n.id AS page, n.scope AS own, n.parent_id, NULL::uuid AS id, NULL::text AS scope
        FROM cowork_nodes n WHERE n.scope IS NOT NULL
        UNION ALL
        SELECT up.page, up.own, n.parent_id, n.id, n.scope
        FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT up.page INTO v_page FROM up WHERE CASE
        WHEN up.own = 'everyone' AND up.scope = 'listed' THEN true
        WHEN up.own = 'everyone' AND up.scope = 'everyone' THEN EXISTS (
            SELECT 1 FROM cowork_shares a WHERE a.node_id = up.id AND NOT a.page_only AND NOT EXISTS (
                SELECT 1 FROM cowork_shares s WHERE s.node_id = up.page AND NOT s.page_only
                  AND s.recipient_grn = a.recipient_grn AND cowork_role_rank(s.role) >= cowork_role_rank(a.role)))
        WHEN up.own = 'listed' AND up.scope = 'listed' THEN EXISTS (
            SELECT 1 FROM cowork_shares s WHERE s.node_id = up.page AND NOT s.page_only AND NOT EXISTS (
                SELECT 1 FROM cowork_shares a WHERE a.node_id = up.id AND NOT a.page_only
                  AND cowork_role_rank(a.role) >= cowork_role_rank(s.role)
                  AND (a.recipient_grn = s.recipient_grn OR EXISTS (
                      SELECT 1 FROM group_members m LEFT JOIN registered_bots b ON b.grn = m.member_grn
                      WHERE m.group_grn = a.recipient_grn AND m.member_grn = s.recipient_grn
                        AND (b.grn IS NULL OR EXISTS (SELECT 1 FROM group_members o
                            WHERE o.group_grn = m.group_grn AND o.member_grn = b.owner_grn))))))
        ELSE false END
    LIMIT 1;
    IF v_page IS NOT NULL THEN
        RAISE EXCEPTION 'page % is open otherwise than the pages above it let it be', v_page;
    END IF;
END
$$;

DROP TRIGGER policy_outbox_bot_pages ON registered_bots;
DROP TRIGGER policy_outbox_bot_pages_deleted ON registered_bots;
DROP FUNCTION policy_outbox_track_bot_pages();
DROP TRIGGER cowork_share_stands ON cowork_shares;
DROP FUNCTION cowork_share_stands();
DROP TRIGGER cowork_scope_let_go ON cowork_nodes;
DROP FUNCTION cowork_scope_let_go();
DROP TRIGGER cowork_scope_stands ON cowork_nodes;
DROP FUNCTION cowork_scope_stands();
DROP TRIGGER policy_outbox_cowork_nodes ON cowork_nodes;
ALTER TABLE cowork_nodes DROP COLUMN listed_only;
ALTER TABLE cowork_nodes ADD COLUMN listed_only boolean NOT NULL DEFAULT false;
UPDATE cowork_nodes SET listed_only = true WHERE scope = 'listed';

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
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_document_grn(n.org_grn, n.id)
              AND NOT policy_document_shut(n.id)
        UNION ALL
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Listing' AND n.listed_only AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_listing_grn(n.org_grn, n.id, substr(split_part(p_id, '/', 4), 38))
        UNION ALL
        SELECT org_grn, NULL FROM projects
            WHERE p_type = 'Iam::Project' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM users
            WHERE p_type = 'Iam::User' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id AND bot_is(grn, 'recorded')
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
        SELECT org_grn, NULL FROM placed_bots
            WHERE p_type = 'Iam::Bot' AND id = split_part(p_id, '/', 4) AND grn = p_id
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
                             'Iam::Installation', 'Iam::Listing')
        UNION ALL
        SELECT 'Iam::Org', n.org_grn FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND n.parent_id IS NULL
        UNION ALL
        SELECT 'Iam::Document', cowork_document_grn(q.org_grn, q.id) FROM cowork_nodes n
            JOIN cowork_nodes q ON q.id = n.parent_id
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
        UNION ALL
        SELECT 'Iam::Listing', cowork_listing_grn(n.org_grn, n.id, CASE WHEN s.page_only THEN 'page-' ELSE '' END || s.role) FROM cowork_shares s
            JOIN cowork_nodes n ON n.id = s.node_id
            WHERE p_type IN ('Iam::User', 'Iam::Bot', 'Iam::Team')
              AND s.recipient_grn = p_id AND n.listed_only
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

CREATE OR REPLACE FUNCTION policy_document_shut(p_node uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.org_grn FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.org_grn FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT EXISTS (
        SELECT 1 FROM up JOIN policy_outbox o
            ON o.entity_type = 'Iam::DocumentAccess'
           AND o.entity_id = 'restrict ' || cowork_document_grn(up.org_grn, up.id)
        WHERE o.set_aside_at IS NOT NULL)
$$;

CREATE OR REPLACE FUNCTION cowork_managers(p_node uuid) RETURNS TABLE (user_grn text)
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.listed_only FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.listed_only FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    ), named AS (
        SELECT s.recipient_grn AS who FROM cowork_shares s WHERE s.node_id = p_node AND s.role = 'manage'
        UNION
        SELECT m.member_grn FROM cowork_shares s JOIN group_members m ON m.group_grn = s.recipient_grn
        WHERE s.node_id = p_node AND s.role = 'manage'
    )
    SELECT o.user_grn FROM org_members o JOIN named ON named.who = o.user_grn
    WHERE o.org_grn = (SELECT n.org_grn FROM cowork_nodes n WHERE n.id = p_node)
      AND NOT EXISTS (
          SELECT 1 FROM up
          WHERE up.listed_only AND cowork_list_rank(up.id, o.user_grn) < cowork_role_rank('manage'))
$$;

CREATE OR REPLACE FUNCTION cowork_reach(p_node uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.listed_only, 1 AS depth FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.listed_only, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT md5(coalesce(string_agg(up.id || ' ' || up.listed_only || ' ' || coalesce((
        SELECT string_agg(s.recipient_grn || ' ' || s.role || CASE WHEN s.page_only THEN ' page' ELSE '' END, ' '
                          ORDER BY s.recipient_grn, s.page_only)
        FROM cowork_shares s WHERE s.node_id = up.id), ''), '|' ORDER BY up.depth), ''))
    FROM up
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_cowork_node() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row cowork_nodes%ROWTYPE;
    v_home boolean;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Document', cowork_document_grn(v_row.org_grn, v_row.id));
    -- What is under a page that comes from under a refused restriction, or
    -- goes under one, is fed again or taken out with it.
    IF TG_OP = 'UPDATE' AND NEW.parent_id IS DISTINCT FROM OLD.parent_id
       AND (policy_document_shut(OLD.parent_id) OR policy_document_shut(NEW.id)) THEN
        PERFORM policy_outbox_mark_subtree(NEW.id);
    END IF;
    v_home := v_row.parent_id IS NOT NULL
        AND EXISTS (SELECT 1 FROM cowork_nodes m WHERE m.id = v_row.parent_id AND m.reserved = 'memory');
    IF TG_OP <> 'INSERT' OR v_row.listed_only OR v_home THEN
        PERFORM policy_outbox_mark('Iam::DocumentAccess',
            'restrict ' || cowork_document_grn(v_row.org_grn, v_row.id));
    END IF;
    IF v_row.listed_only OR (TG_OP = 'UPDATE' AND OLD.listed_only) THEN
        PERFORM policy_outbox_mark('Iam::Listing', cowork_listing_grn(v_row.org_grn, v_row.id, role))
        FROM unnest(ARRAY['view', 'comment', 'edit', 'manage', 'page-view', 'page-comment', 'page-edit']) AS role;
        PERFORM policy_outbox_mark(CASE split_part(s.recipient_grn, '/', 3)
                                       WHEN 'user' THEN 'Iam::User'
                                       WHEN 'bot' THEN 'Iam::Bot'
                                       ELSE 'Iam::Team' END, s.recipient_grn)
        FROM cowork_shares s WHERE s.node_id = v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_cowork_nodes
    AFTER INSERT OR DELETE OR UPDATE OF parent_id, listed_only ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_cowork_node();

DROP TABLE cowork_stamp_key;
DROP FUNCTION cowork_deciding_page(uuid);
DROP FUNCTION cowork_page_author(uuid);
DROP FUNCTION cowork_in_memory(uuid);
DROP FUNCTION cowork_author_person(text);
ALTER TABLE cowork_nodes DROP COLUMN scope, DROP COLUMN author_keeps;
ALTER TABLE cowork_shares DROP COLUMN from_author;

INSERT INTO policy_outbox (entity_type, entity_id)
SELECT 'Iam::Document', cowork_document_grn(n.org_grn, n.id) FROM cowork_nodes n WHERE (SELECT enabled FROM policy_feed)
UNION ALL
SELECT 'Iam::DocumentAccess', 'restrict ' || cowork_document_grn(n.org_grn, n.id) FROM cowork_nodes n
WHERE (SELECT enabled FROM policy_feed) AND n.listed_only
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1,
    set_aside_code = NULL, set_aside_reason = NULL, set_aside_at = NULL;
