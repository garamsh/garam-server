-- A page has a scope of its own or follows the page above it (garam
-- ADR-0527, ADR-0507). `listed` opens it to who is on its list, and
-- `everyone` to the organization, with its shares for who holds another
-- role there. Null follows. What the nearest scope says holds alone.
--
-- No page opens to anybody by this migration (ADR-0507 decision 20).
SET LOCAL lock_timeout = '5s';
LOCK TABLE cowork_nodes, cowork_shares, cowork_publications IN ACCESS EXCLUSIVE MODE;
LOCK TABLE group_members, org_members, orgs, registered_bots IN SHARE MODE;

DROP TRIGGER policy_outbox_cowork_nodes ON cowork_nodes;
ALTER TABLE cowork_nodes
    ADD COLUMN scope text CONSTRAINT cowork_nodes_scope_check CHECK (scope IN ('listed', 'everyone')),
    ADD COLUMN author_keeps boolean NOT NULL DEFAULT true;
ALTER TABLE cowork_shares
    ADD COLUMN from_author boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT cowork_shares_from_author_check CHECK (NOT from_author OR role = 'manage' AND node_id IS NOT NULL);

-- The key a preview of a change of scope is stamped under, which every
-- server reads, so the one that confirms need not be the one that
-- previewed (ADR-0507 decision 9).
CREATE TABLE cowork_stamp_key (
    one boolean PRIMARY KEY DEFAULT true CHECK (one),
    key bytea NOT NULL CHECK (octet_length(key) >= 32)
);
INSERT INTO cowork_stamp_key (key) VALUES (uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()));

-- The person a page's author is: themselves, or who registered the bot
-- that wrote it. A bot the organization declares is nobody's.
CREATE FUNCTION cowork_author_person(p_author text) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN grn_type(p_author) = 'user' THEN p_author
                ELSE (SELECT r.owner_grn FROM registered_bots r WHERE r.grn = p_author) END
$$;

-- Whether a page is the one kept for the bots' memory or under it.
CREATE FUNCTION cowork_in_memory(p_node uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.parent_id, n.reserved FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.parent_id, n.reserved FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT EXISTS (SELECT 1 FROM up WHERE up.reserved = 'memory')
$$;

-- Who reads, comments on and writes a page for having written it: its
-- author's person, while it follows and they keep it. Every query of who
-- reads a page asks this one (ADR-0507 decision 23).
CREATE FUNCTION cowork_page_author(p_node uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    SELECT cowork_author_person(n.author_grn) FROM cowork_nodes n
    WHERE n.id = p_node AND n.scope IS NULL AND n.author_keeps AND NOT cowork_in_memory(n.id)
$$;

-- The page whose scope holds for a page: itself or the nearest above with
-- a scope. None is everyone in the organization.
CREATE FUNCTION cowork_deciding_page(p_node uuid) RETURNS uuid
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.scope FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.scope FROM up JOIN cowork_nodes n ON n.id = up.parent_id
        WHERE up.scope IS NULL
    )
    SELECT up.id FROM up WHERE up.scope IS NOT NULL
$$;

-- Who is in a team as the policy feed says it: a registered bot where its
-- owner is in the team too (policy_entity_state).
CREATE FUNCTION pg_temp.in_team(p_team text, p_who text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM group_members m LEFT JOIN registered_bots b ON b.grn = m.member_grn
        WHERE m.group_grn = p_team AND m.member_grn = p_who
          AND (b.grn IS NULL OR EXISTS (
              SELECT 1 FROM group_members o WHERE o.group_grn = m.group_grn AND o.member_grn = b.owner_grn)))
$$;
-- The strongest role a page's shares give somebody, by name or through a
-- team, 0 for none.
CREATE FUNCTION pg_temp.held(p_node uuid, p_who text) RETURNS integer
LANGUAGE sql STABLE AS $$
    SELECT coalesce(max(cowork_role_rank(s.role)), 0) FROM cowork_shares s
    WHERE s.node_id = p_node AND NOT s.page_only
      AND (s.recipient_grn = p_who OR pg_temp.in_team(s.recipient_grn, p_who))
$$;

-- Every page with the nearest listed page above it and how deep it is.
CREATE TEMP TABLE scope_tree ON COMMIT DROP AS
WITH RECURSIVE down AS (
    SELECT n.id, n.org_grn, n.listed_only, NULL::uuid AS above, n.reserved IS NOT DISTINCT FROM 'memory' AS memory, 1 AS depth
    FROM cowork_nodes n WHERE n.parent_id IS NULL
    UNION ALL
    SELECT n.id, n.org_grn, n.listed_only, CASE WHEN d.listed_only THEN d.id ELSE d.above END, d.memory, d.depth + 1
    FROM down d JOIN cowork_nodes n ON n.parent_id = d.id
)
SELECT * FROM down;
CREATE UNIQUE INDEX ON scope_tree (id);
ANALYZE scope_tree;

-- A public link that a listed page above holds back stays held back: the
-- one page that is asked about from now on is not among those it was
-- published under.
WITH RECURSIVE up AS (
    SELECT p.node_id AS page, n.id, n.parent_id, n.listed_only, 1 AS depth
    FROM cowork_publications p JOIN cowork_nodes n ON n.id = p.node_id
    UNION ALL
    SELECT up.page, n.id, n.parent_id, n.listed_only, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
), held_back AS (
    SELECT up.page, (array_agg(up.id ORDER BY up.depth))[1] AS nearest
    FROM up JOIN cowork_publications p ON p.node_id = up.page
    WHERE up.listed_only GROUP BY up.page HAVING bool_or(NOT up.id = ANY(p.restricted))
)
UPDATE cowork_publications p SET restricted = array_remove(p.restricted, h.nearest)
FROM held_back h WHERE h.page = p.node_id;

-- A page no listed page holds and whose shares give more than every
-- member has, or for a bot more than edit, is open to everyone with the
-- shares that reached it.
CREATE TEMP TABLE scope_opened ON COMMIT DROP AS
SELECT t.id FROM scope_tree t JOIN orgs o ON o.grn = t.org_grn
WHERE NOT t.listed_only AND t.above IS NULL AND NOT t.memory AND EXISTS (
    SELECT 1 FROM cowork_shares s WHERE s.node_id = t.id AND NOT s.page_only
      AND cowork_role_rank(s.role) > CASE WHEN grn_type(s.recipient_grn) = 'bot' THEN cowork_role_rank('edit')
                                          ELSE coalesce(cowork_role_rank(o.cowork_default_role), 0) END);
CREATE TEMP TABLE scope_reached ON COMMIT DROP AS
WITH RECURSIVE up AS (
    SELECT p.id AS page, n.id, n.parent_id, 1 AS depth FROM scope_opened p JOIN cowork_nodes n ON n.id = p.id
    UNION ALL
    SELECT up.page, n.id, n.parent_id, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
)
SELECT DISTINCT ON (up.page, s.recipient_grn) up.page, s.recipient_grn, s.role, s.shared_by, s.shared_at
FROM up JOIN cowork_shares s ON s.node_id = up.id AND NOT s.page_only
ORDER BY up.page, s.recipient_grn, cowork_role_rank(s.role) DESC, up.depth;

-- From the top down, the list of a listed page is cut to whom the list of
-- the nearest listed page above lets in too, each by the lesser role. A
-- team stays where that list names it. Where it does not, or gives one of
-- its people less than both lists do, they are named.
DO $$
DECLARE
    v_page record;
BEGIN
    FOR v_page IN SELECT t.id, t.above FROM scope_tree t WHERE t.listed_only AND t.above IS NOT NULL ORDER BY t.depth, t.id LOOP
        CREATE TEMP TABLE scope_cut ON COMMIT DROP AS
        WITH whole AS (
            SELECT s.* FROM cowork_shares s WHERE s.node_id = v_page.id AND NOT s.page_only
        ), teams AS (
            SELECT w.recipient_grn AS who, least(cowork_role_rank(w.role), cowork_role_rank(a.role)) AS held, w.shared_by, w.shared_at
            FROM whole w JOIN cowork_shares a ON a.node_id = v_page.above AND NOT a.page_only AND a.recipient_grn = w.recipient_grn
            WHERE grn_type(w.recipient_grn) = 'group'
        ), singles AS (
            SELECT DISTINCT ON (one.who) one.who, one.shared_by, one.shared_at FROM (
                SELECT w.recipient_grn AS who, w.shared_by, w.shared_at FROM whole w WHERE grn_type(w.recipient_grn) <> 'group'
                UNION ALL
                SELECT m.member_grn, w.shared_by, w.shared_at FROM whole w JOIN group_members m ON m.group_grn = w.recipient_grn
            ) one ORDER BY one.who, one.shared_at
        ), both_hold AS (
            SELECT s.*, least(pg_temp.held(v_page.id, s.who), pg_temp.held(v_page.above, s.who),
                              CASE WHEN grn_type(s.who) = 'bot' THEN cowork_role_rank('edit') END) AS held
            FROM singles s
        )
        SELECT t.who, t.held, t.shared_by, t.shared_at FROM teams t
        UNION ALL
        SELECT b.who, b.held, b.shared_by, b.shared_at FROM both_hold b
        WHERE b.held > coalesce((SELECT max(t.held) FROM teams t WHERE pg_temp.in_team(t.who, b.who)), 0);

        DELETE FROM cowork_shares s WHERE s.node_id = v_page.id AND NOT s.page_only
          AND NOT EXISTS (SELECT 1 FROM scope_cut c WHERE c.who = s.recipient_grn);
        INSERT INTO cowork_shares AS s (node_id, recipient_grn, role, shared_by, shared_at)
        SELECT v_page.id, c.who, (ARRAY['view', 'comment', 'edit', 'manage'])[c.held], c.shared_by, c.shared_at FROM scope_cut c
        ON CONFLICT (node_id, recipient_grn, page_only) DO UPDATE SET role = EXCLUDED.role WHERE s.role <> EXCLUDED.role;
        DROP TABLE scope_cut;

        -- A share of the page alone was held back by the list above too.
        DELETE FROM cowork_shares s WHERE s.node_id = v_page.id AND s.page_only AND pg_temp.held(v_page.above, s.recipient_grn) = 0;
        UPDATE cowork_shares s SET role = (ARRAY['view', 'comment', 'edit', 'manage'])[pg_temp.held(v_page.above, s.recipient_grn)]
        WHERE s.node_id = v_page.id AND s.page_only AND pg_temp.held(v_page.above, s.recipient_grn) < cowork_role_rank(s.role);
    END LOOP;
END
$$;

-- Who wrote a page that follows keeps it where they write it now.
WITH RECURSIVE wrote AS (
    SELECT t.id, t.org_grn, t.above, cowork_author_person(n.author_grn) AS who
    FROM scope_tree t JOIN cowork_nodes n ON n.id = t.id
    WHERE NOT t.listed_only AND NOT t.memory AND NOT EXISTS (SELECT 1 FROM scope_opened p WHERE p.id = t.id)
), up AS (
    SELECT w.id AS page, w.who, n.id, n.parent_id FROM wrote w JOIN cowork_nodes n ON n.id = w.id WHERE w.above IS NULL AND w.who IS NOT NULL
    UNION ALL
    SELECT up.page, up.who, n.id, n.parent_id FROM up JOIN cowork_nodes n ON n.id = up.parent_id
), shared AS (
    SELECT DISTINCT up.page FROM up JOIN cowork_shares s ON s.node_id = up.id AND (NOT s.page_only OR up.id = up.page)
    WHERE cowork_role_rank(s.role) >= cowork_role_rank('edit')
      AND (s.recipient_grn = up.who OR pg_temp.in_team(s.recipient_grn, up.who))
)
UPDATE cowork_nodes n SET author_keeps = false
FROM wrote w JOIN orgs o ON o.grn = w.org_grn
WHERE n.id = w.id AND w.who IS NOT NULL AND NOT (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = w.org_grn AND m.user_grn = w.who)
    AND CASE WHEN w.above IS NOT NULL THEN pg_temp.held(w.above, w.who) >= cowork_role_rank('edit')
             ELSE coalesce(cowork_role_rank(o.cowork_default_role), 0) >= cowork_role_rank('edit')
                  OR EXISTS (SELECT 1 FROM shared s WHERE s.page = w.id) END);

-- A page that follows has no share of its own.
UPDATE cowork_nodes n SET scope = CASE WHEN n.listed_only THEN 'listed' ELSE 'everyone' END
WHERE n.listed_only OR EXISTS (SELECT 1 FROM scope_opened p WHERE p.id = n.id);
DELETE FROM cowork_shares s USING cowork_nodes n WHERE n.id = s.node_id AND n.scope IS NULL AND NOT s.page_only;
INSERT INTO cowork_shares AS s (node_id, recipient_grn, role, shared_by, shared_at)
SELECT r.page, r.recipient_grn, r.role, r.shared_by, r.shared_at FROM scope_reached r
ON CONFLICT (node_id, recipient_grn, page_only) DO UPDATE SET role = EXCLUDED.role WHERE s.role <> EXCLUDED.role;

-- listed_only is what scope says from here on: what reads it goes on
-- reading the truth, and what writes it fails.
ALTER TABLE cowork_nodes DROP COLUMN listed_only;
ALTER TABLE cowork_nodes ADD COLUMN listed_only boolean NOT NULL GENERATED ALWAYS AS (coalesce(scope = 'listed', false)) STORED;

-- Who manages a page is who its own list gives manage. A list above it
-- takes that from nobody.
CREATE OR REPLACE FUNCTION cowork_managers(p_node uuid) RETURNS TABLE (user_grn text)
LANGUAGE sql STABLE AS $$
    SELECT o.user_grn FROM cowork_nodes n JOIN org_members o ON o.org_grn = n.org_grn
    WHERE n.id = p_node AND cowork_list_rank(n.id, o.user_grn) = cowork_role_rank('manage')
$$;

-- A listed page nobody is left to manage goes to a manager of the nearest
-- listed page above it, and else to the owner of longest standing
-- (ADR-0507 decision 18).
DO $$
DECLARE
    v_page record;
    v_who text;
BEGIN
    FOR v_page IN SELECT t.id, t.org_grn, t.above FROM scope_tree t
                  WHERE t.listed_only AND NOT EXISTS (SELECT 1 FROM cowork_managers(t.id)) ORDER BY t.depth, t.id LOOP
        SELECT m.user_grn INTO v_who FROM org_members m
        WHERE m.org_grn = v_page.org_grn
          AND CASE WHEN v_page.above IS NULL THEN m.role = 'owner'
                   ELSE m.user_grn IN (SELECT c.user_grn FROM cowork_managers(v_page.above) c) END
        ORDER BY m.suspended_at IS NOT NULL, m.created_at, m.user_grn
        LIMIT 1;
        CONTINUE WHEN v_who IS NULL;
        INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES (v_page.id, v_who, 'manage', v_page.org_grn)
        ON CONFLICT (node_id, recipient_grn, page_only) DO UPDATE SET role = 'manage';
    END LOOP;
END
$$;

-- The pages kept for the bots' memory, what is under them, the page of
-- the skills and a room have no scope of their own.
CREATE FUNCTION cowork_scope_stands() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.reserved IS NOT NULL OR NEW.kind = 'chat_room' OR cowork_in_memory(NEW.parent_id) THEN
        RAISE EXCEPTION 'page % has no scope of its own', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cowork_nodes_scope_place';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER cowork_scope_stands BEFORE INSERT OR UPDATE OF scope, parent_id, reserved, kind ON cowork_nodes
    FOR EACH ROW WHEN (NEW.scope IS NOT NULL) EXECUTE FUNCTION cowork_scope_stands();

CREATE FUNCTION cowork_scope_let_go() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM cowork_shares s WHERE s.node_id = NEW.id AND NOT s.page_only) THEN
        RAISE EXCEPTION 'page % follows and keeps shares of its own', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cowork_nodes_scope_shares';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER cowork_scope_let_go BEFORE UPDATE OF scope ON cowork_nodes
    FOR EACH ROW WHEN (NEW.scope IS NULL AND OLD.scope IS NOT NULL) EXECUTE FUNCTION cowork_scope_let_go();

-- A share stands on a page with a scope. None of a page alone is made any
-- more; those from before stay.
CREATE FUNCTION cowork_share_stands() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.page_only OR NOT EXISTS (SELECT 1 FROM cowork_nodes n WHERE n.id = NEW.node_id AND n.scope IS NOT NULL) THEN
        RAISE EXCEPTION 'page % has no scope to share', NEW.node_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cowork_shares_scope';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER cowork_share_stands BEFORE INSERT OR UPDATE OF node_id, page_only ON cowork_shares
    FOR EACH ROW WHEN (NEW.node_id IS NOT NULL) EXECUTE FUNCTION cowork_share_stands();

-- What a page's lists reach ends at the page whose scope holds.
CREATE OR REPLACE FUNCTION cowork_reach(p_node uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.scope, 1 AS depth FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.scope, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
        WHERE up.scope IS NULL
    )
    SELECT md5(coalesce(cowork_page_author(p_node), '') || '|'
        || coalesce(string_agg(up.id || ' ' || coalesce(up.scope, '') || ' ' || coalesce((
        SELECT string_agg(s.recipient_grn || ' ' || s.role || CASE WHEN s.page_only THEN ' page' ELSE '' END, ' '
                          ORDER BY s.recipient_grn, s.page_only)
        FROM cowork_shares s WHERE s.node_id = up.id), ''), '|' ORDER BY up.depth), ''))
    FROM up
$$;

CREATE OR REPLACE FUNCTION policy_document_shut(p_node uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.org_grn, n.scope FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.org_grn, n.scope FROM up JOIN cowork_nodes n ON n.id = up.parent_id
        WHERE up.scope IS NULL
    )
    SELECT EXISTS (
        SELECT 1 FROM up JOIN policy_outbox o
            ON o.entity_type = 'Iam::DocumentAccess'
           AND o.entity_id = 'restrict ' || cowork_document_grn(up.org_grn, up.id)
        WHERE o.set_aside_at IS NOT NULL)
$$;

-- A page with a scope hangs from its organization and one that follows
-- from the page above it, with who wrote it.
DROP FUNCTION policy_entity_state(text, text);
CREATE FUNCTION policy_entity_state(p_type text, p_id text)
 RETURNS TABLE(org text, members text, parent_types text[], parent_ids text[], operations text[], author text)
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
              AND (n.parent_id IS NULL OR n.scope IS NOT NULL)
        UNION ALL
        SELECT 'Iam::Document', cowork_document_grn(q.org_grn, q.id) FROM cowork_nodes n
            JOIN cowork_nodes q ON q.id = n.parent_id
            WHERE p_type = 'Iam::Document' AND n.id = cowork_document_id(p_id)
              AND n.scope IS NULL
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
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C"),
           CASE WHEN p_type = 'Iam::Document' THEN cowork_page_author(cowork_document_id(p_id)) END
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$function$;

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
    IF TG_OP = 'UPDATE' AND NEW.parent_id IS NOT DISTINCT FROM OLD.parent_id
       AND NEW.scope IS NOT DISTINCT FROM OLD.scope THEN
        RETURN NULL;
    END IF;
    -- What follows a page that comes from under a refused restriction, or
    -- goes under one, is fed again or taken out with it.
    IF TG_OP = 'UPDATE' AND (policy_document_shut(OLD.parent_id) OR policy_document_shut(NEW.id)) THEN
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
    AFTER INSERT OR DELETE OR UPDATE OF parent_id, scope, author_keeps ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_cowork_node();

-- Whose a bot is, is who wrote the bot's pages.
CREATE FUNCTION policy_outbox_track_bot_pages() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::Document', cowork_document_grn(n.org_grn, n.id))
    FROM cowork_nodes n WHERE n.org_grn = OLD.org_grn AND n.author_grn = OLD.grn AND n.scope IS NULL;
    RETURN NULL;
END
$$;
CREATE TRIGGER policy_outbox_bot_pages AFTER UPDATE OF owner_grn ON registered_bots
    FOR EACH ROW WHEN (NEW.owner_grn IS DISTINCT FROM OLD.owner_grn) EXECUTE FUNCTION policy_outbox_track_bot_pages();
CREATE TRIGGER policy_outbox_bot_pages_deleted AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_bot_pages();

-- The policy service is told of each page's place and author, of each
-- restriction's new text and of each organization's permit for authors.
-- The shares that changed marked themselves and whom they name.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT 'Iam::Document', cowork_document_grn(n.org_grn, n.id) FROM cowork_nodes n WHERE (SELECT enabled FROM policy_feed)
UNION ALL
SELECT 'Iam::DocumentAccess', 'restrict ' || cowork_document_grn(n.org_grn, n.id) FROM cowork_nodes n
WHERE (SELECT enabled FROM policy_feed) AND n.listed_only
UNION ALL
SELECT 'Iam::DocumentAccess', 'default ' || o.grn FROM orgs o WHERE (SELECT enabled FROM policy_feed)
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1,
    set_aside_code = NULL, set_aside_reason = NULL, set_aside_at = NULL;
DROP TABLE scope_tree, scope_opened, scope_reached;
DROP FUNCTION pg_temp.held(uuid, text);
DROP FUNCTION pg_temp.in_team(text, text);
