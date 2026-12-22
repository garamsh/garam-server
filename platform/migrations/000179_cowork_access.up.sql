-- Access to a Cowork page is IAM alone, decided per page (garam-server
-- ADR-0356 decision 9, ADR-0373). A page is the entity Iam::Document,
-- fed with its parent page or its organization; a page shared "only to
-- those listed" is also the entity Iam::Listing, which each principal it
-- shares with is in; and the permits and forbids a page holds are the
-- policies one mark kind, Iam::DocumentAccess, delivers.
--
-- What this adds: orgs.cowork_default_role, the role the members hold
-- where no page says otherwise (view, comment or edit, edit where it
-- was never set); cowork_nodes.listed_only; the roles view and manage of
-- a share. A share's recipient may be a team (a GRN of type group).
--
-- What this does to stored rows: every share, every page and every
-- organization is marked, so the policy service holds them once the feed
-- delivers; no value is changed or dropped. A share row of the roles
-- comment and edit keeps its role.

LOCK TABLE cowork_nodes, cowork_shares, orgs IN SHARE MODE;

ALTER TABLE orgs
    ADD COLUMN cowork_default_role text NOT NULL DEFAULT 'edit'
        CHECK (cowork_default_role IN ('view', 'comment', 'edit'));

ALTER TABLE cowork_nodes ADD COLUMN listed_only boolean NOT NULL DEFAULT false;

ALTER TABLE cowork_shares DROP CONSTRAINT cowork_shares_role_check;
ALTER TABLE cowork_shares
    ADD CONSTRAINT cowork_shares_role_check CHECK (role IN ('view', 'comment', 'edit', 'manage'));

-- A page's entity ID: grn:<org>/iam/document/<page id>, and the ID of the
-- listing of the principals it is shared with, grn:<org>/iam/listing/<page id>.
CREATE FUNCTION cowork_document_grn(p_org text, p_id uuid) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT 'grn:' || grn_id(p_org) || '/iam/document/' || p_id::text
$$;

CREATE FUNCTION cowork_listing_grn(p_org text, p_id uuid) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT 'grn:' || grn_id(p_org) || '/iam/listing/' || p_id::text
$$;

-- The page an entity ID of either kind names, or NULL where it names none.
CREATE FUNCTION cowork_document_id(p_id text) RETURNS uuid
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE WHEN split_part(p_id, '/', 4) ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                THEN split_part(p_id, '/', 4)::uuid END
$$;

ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_entity_type_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_entity_type_check
    CHECK (entity_type IN ('Iam::Org', 'Iam::OrgMembers', 'Iam::Team', 'Iam::Project',
                           'Iam::User', 'Iam::Bot', 'Iam::Operator', 'Iam::RoleLink',
                           'Iam::ScopedRoleLink', 'Iam::Supervisor', 'Iam::Installation',
                           'Iam::Instance', 'Iam::BotLink', 'Iam::TeamLink',
                           'Iam::Document', 'Iam::Listing', 'Iam::DocumentAccess'));

-- A page's restriction the policy service refuses for good is set aside
-- like a link is, and kept for the refusal's code and reason: a mark of
-- no other page kind is, so the page's entity and shares wait for it.
ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_set_aside_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_set_aside_check CHECK (
    (set_aside_code IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_reason IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_at IS NULL
         OR entity_type IN ('Iam::RoleLink', 'Iam::ScopedRoleLink', 'Iam::BotLink',
                            'Iam::TeamLink', 'Iam::DocumentAccess')));

-- What one Iam::DocumentAccess mark names, by its first word:
--   share <page GRN> <principal GRN>: the role the principal holds on the
--       page by a share, no row where it holds none.
--   restrict <page GRN>: whether the page is shared only to those listed,
--       and, for a bot's home page, the bot and its owner.
--   default <organization GRN>: the organization's default role.
CREATE FUNCTION policy_document_share_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT s.role FROM cowork_shares s
        JOIN cowork_nodes n ON n.id = s.node_id
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
      AND s.recipient_grn = split_part(p_id, ' ', 3)
$$;

CREATE FUNCTION policy_document_restrict_state(p_id text)
    RETURNS TABLE (listed boolean, home_bot text, home_owner text)
LANGUAGE sql STABLE AS $$
    SELECT n.listed_only,
           CASE WHEN m.id IS NOT NULL THEN n.author_grn END,
           CASE WHEN m.id IS NOT NULL THEN (SELECT r.owner_grn FROM registered_bots r WHERE r.grn = n.author_grn) END
    FROM cowork_nodes n
        LEFT JOIN cowork_nodes m ON m.id = n.parent_id AND m.reserved = 'memory'
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
$$;

CREATE FUNCTION policy_document_default_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT cowork_default_role FROM orgs WHERE grn = split_part(p_id, ' ', 2)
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
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_document_grn(n.org_grn, n.id)
        UNION ALL
        SELECT n.org_grn, NULL FROM cowork_nodes n
            WHERE p_type = 'Iam::Listing' AND n.listed_only AND n.id = cowork_document_id(p_id)
              AND p_id = cowork_listing_grn(n.org_grn, n.id)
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
        SELECT 'Iam::OrgMembers', n.org_grn FROM cowork_nodes n
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND n.listed_only
        UNION ALL
        SELECT 'Iam::Listing', cowork_listing_grn(n.org_grn, n.id) FROM cowork_shares s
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

-- A page marks itself and, where it holds a restriction, that too.
CREATE FUNCTION policy_outbox_track_cowork_node() RETURNS trigger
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
    v_home := v_row.parent_id IS NOT NULL
        AND EXISTS (SELECT 1 FROM cowork_nodes m WHERE m.id = v_row.parent_id AND m.reserved = 'memory');
    IF TG_OP <> 'INSERT' OR v_row.listed_only OR v_home THEN
        PERFORM policy_outbox_mark('Iam::DocumentAccess',
            'restrict ' || cowork_document_grn(v_row.org_grn, v_row.id));
    END IF;
    IF v_row.listed_only OR (TG_OP = 'UPDATE' AND OLD.listed_only) THEN
        PERFORM policy_outbox_mark('Iam::Listing', cowork_listing_grn(v_row.org_grn, v_row.id));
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

-- A share marks its own pair and, where the page is listed, the
-- principal, whose parents then name the page's listing.
CREATE FUNCTION policy_outbox_track_cowork_share() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row cowork_shares%ROWTYPE;
    v_org text;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    IF v_row.node_id IS NULL THEN
        RETURN NULL;
    END IF;
    SELECT org_grn INTO v_org FROM cowork_nodes WHERE id = v_row.node_id;
    IF v_org IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::DocumentAccess',
        'share ' || cowork_document_grn(v_org, v_row.node_id) || ' ' || v_row.recipient_grn);
    PERFORM policy_outbox_mark(CASE split_part(v_row.recipient_grn, '/', 3)
                                   WHEN 'user' THEN 'Iam::User'
                                   WHEN 'bot' THEN 'Iam::Bot'
                                   ELSE 'Iam::Team' END, v_row.recipient_grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_cowork_shares
    AFTER INSERT OR DELETE OR UPDATE OF role, recipient_grn ON cowork_shares
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_cowork_share();

-- An organization marks its default role.
CREATE FUNCTION policy_outbox_track_org_default() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::DocumentAccess', 'default ' || NEW.grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_org_default
    AFTER INSERT OR UPDATE OF cowork_default_role ON orgs
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_org_default();

-- A member who leaves an organization takes their shares of its pages
-- with them, and a page shared only to those listed never loses its
-- last manager (cowork.no_manager): where the leaving member was the
-- last one, an owner of the organization is listed with manage, shared
-- by the organization itself, which is the record of it.
CREATE FUNCTION cowork_keep_a_manager() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    -- The pages the leaving member is named on are locked in one order,
    -- before their managers are read, as a team's deletion locks them,
    -- so the two leaving together cannot each see the other's manager.
    PERFORM 1 FROM cowork_nodes n
    WHERE n.org_grn = OLD.org_grn
      AND EXISTS (SELECT 1 FROM cowork_shares s WHERE s.node_id = n.id AND s.recipient_grn = OLD.user_grn)
    ORDER BY n.id
    FOR UPDATE OF n;

    DELETE FROM cowork_shares s USING cowork_nodes n
    WHERE n.id = s.node_id AND n.org_grn = OLD.org_grn AND s.recipient_grn = OLD.user_grn;

    INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by)
    SELECT n.id, o.user_grn, 'manage', n.org_grn
    FROM cowork_nodes n
        CROSS JOIN LATERAL (
            SELECT m.user_grn FROM org_members m
            WHERE m.org_grn = n.org_grn AND m.role = 'owner'
            ORDER BY m.created_at, m.user_grn LIMIT 1
        ) o
    WHERE n.org_grn = OLD.org_grn AND n.listed_only
      AND NOT EXISTS (
          SELECT 1 FROM cowork_shares s
          WHERE s.node_id = n.id AND s.role = 'manage'
            AND split_part(s.recipient_grn, '/', 3) IN ('user', 'group'))
    ON CONFLICT (node_id, recipient_grn) DO UPDATE SET role = 'manage';
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_keep_a_manager
    AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION cowork_keep_a_manager();

-- A feed that is already on: every page, every organization and every
-- share is marked, so each is delivered under the rules above.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT t, id FROM (
    SELECT 'Iam::Document' AS t, cowork_document_grn(org_grn, id) AS id FROM cowork_nodes
    UNION ALL SELECT 'Iam::Listing', cowork_listing_grn(org_grn, id) FROM cowork_nodes WHERE listed_only
    UNION ALL SELECT 'Iam::DocumentAccess', 'restrict ' || cowork_document_grn(n.org_grn, n.id)
        FROM cowork_nodes n
        WHERE n.listed_only OR EXISTS (SELECT 1 FROM cowork_nodes m
            WHERE m.id = n.parent_id AND m.reserved = 'memory')
    UNION ALL SELECT 'Iam::DocumentAccess', 'default ' || grn FROM orgs
    UNION ALL SELECT 'Iam::DocumentAccess', 'share ' || cowork_document_grn(n.org_grn, n.id) || ' ' || s.recipient_grn
        FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
) live
WHERE (SELECT enabled FROM policy_feed)
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1;
