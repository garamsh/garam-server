-- Takes back 000187. The moves, questions and answers of the tasks go,
-- with the index of them; the pages stay, with the values that make them
-- tasks. A notice of a comment goes, and one of a page stays, unread.
--
-- A page-only share has no form in the earlier model but one that gives
-- what is under the page too, so while there is one this stops, and
-- whoever manages the page takes it off first. It stops too while the
-- policy service has not been told that such a share is gone, since the
-- earlier feed knows no such mark and the service would go on allowing
-- it, and while a row is sealed, as 000186's down does.

LOCK TABLE cowork_nodes, cowork_shares, policy_outbox, cowork_notices, cowork_comments, cowork_copies,
    cowork_task_moves, cowork_questions, cowork_answers IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    IF EXISTS (SELECT 1 FROM cowork_shares WHERE page_only) THEN
        RAISE EXCEPTION 'a page is shared by itself: the earlier model has no such share, and going back would give what is under the page';
    END IF;
    IF EXISTS (SELECT 1 FROM policy_outbox WHERE entity_type = 'Iam::DocumentAccess' AND entity_id LIKE 'page %') THEN
        RAISE EXCEPTION 'the policy service has yet to be told of a share of a page by itself: run the feed until it has none left before going back';
    END IF;
    FOREACH t IN ARRAY ARRAY['cowork_task_moves', 'cowork_questions', 'cowork_answers'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION '% rows of % are sealed; run garam cowork unseal before going back', n, t;
        END IF;
    END LOOP;
END
$$;

DELETE FROM policy_outbox
WHERE entity_type = 'Iam::Listing' AND entity_id ~ '-page-(view|comment|edit)$';

CREATE OR REPLACE FUNCTION cowork_document_id(p_id text) RETURNS uuid
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT CASE WHEN split_part(p_id, '/', 4) ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(-(view|comment|edit|manage))?$'
                THEN left(split_part(p_id, '/', 4), 36)::uuid END
$$;

CREATE OR REPLACE FUNCTION cowork_list_rank(p_node uuid, p_user text) RETURNS integer
LANGUAGE sql STABLE AS $$
    SELECT coalesce(max(cowork_role_rank(s.role)), 0) FROM cowork_shares s
    WHERE s.node_id = p_node
      AND (s.recipient_grn = p_user
           OR s.recipient_grn IN (SELECT m.group_grn FROM group_members m WHERE m.member_grn = p_user))
$$;

CREATE OR REPLACE FUNCTION cowork_reach(p_node uuid) RETURNS text
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up AS (
        SELECT n.id, n.parent_id, n.listed_only, 1 AS depth FROM cowork_nodes n WHERE n.id = p_node
        UNION ALL
        SELECT n.id, n.parent_id, n.listed_only, up.depth + 1 FROM up JOIN cowork_nodes n ON n.id = up.parent_id
    )
    SELECT md5(coalesce(string_agg(up.id || ' ' || up.listed_only || ' ' || coalesce((
        SELECT string_agg(s.recipient_grn || ' ' || s.role, ' ' ORDER BY s.recipient_grn)
        FROM cowork_shares s WHERE s.node_id = up.id), ''), '|' ORDER BY up.depth), ''))
    FROM up
$$;

CREATE OR REPLACE FUNCTION policy_document_share_state(p_id text) RETURNS TABLE (role text)
LANGUAGE sql STABLE AS $$
    SELECT s.role FROM cowork_shares s
        JOIN cowork_nodes n ON n.id = s.node_id
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
      AND s.recipient_grn = split_part(p_id, ' ', 3)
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
        SELECT 'Iam::Listing', cowork_listing_grn(n.org_grn, n.id, s.role) FROM cowork_shares s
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
        FROM unnest(ARRAY['view', 'comment', 'edit', 'manage']) AS role;
        PERFORM policy_outbox_mark(CASE split_part(s.recipient_grn, '/', 3)
                                       WHEN 'user' THEN 'Iam::User'
                                       WHEN 'bot' THEN 'Iam::Bot'
                                       ELSE 'Iam::Team' END, s.recipient_grn)
        FROM cowork_shares s WHERE s.node_id = v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_cowork_share() RETURNS trigger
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

CREATE OR REPLACE FUNCTION cowork_keep_a_manager() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_theirs uuid[];
    v_page record;
    v_who text;
BEGIN
    -- What moves, restricts or lists the organization's pages takes the
    -- same lock, so two that leave together, or one that leaves while a
    -- list changes, each see what the other left.
    PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));

    v_theirs := ARRAY(
        SELECT n.id FROM cowork_nodes n
        WHERE n.org_grn = OLD.org_grn AND n.listed_only
          AND cowork_list_rank(n.id, OLD.user_grn) = cowork_role_rank('manage'));

    DELETE FROM cowork_shares s USING cowork_nodes n
    WHERE n.id = s.node_id AND n.org_grn = OLD.org_grn AND s.recipient_grn = OLD.user_grn;

    -- From the top down, so the page above has its manager by the time one
    -- is looked for under it.
    FOR v_page IN
        WITH RECURSIVE tree AS (
            SELECT n.id, n.listed_only, NULL::uuid AS above, 1 AS depth
            FROM cowork_nodes n WHERE n.org_grn = OLD.org_grn AND n.parent_id IS NULL
            UNION ALL
            SELECT n.id, n.listed_only, CASE WHEN t.listed_only THEN t.id ELSE t.above END, t.depth + 1
            FROM tree t JOIN cowork_nodes n ON n.parent_id = t.id
        )
        SELECT id, above FROM tree WHERE id = ANY(v_theirs) ORDER BY depth, id
    LOOP
        CONTINUE WHEN EXISTS (
            SELECT 1 FROM org_members m
            WHERE m.org_grn = OLD.org_grn AND cowork_list_rank(v_page.id, m.user_grn) = cowork_role_rank('manage'));
        SELECT m.user_grn INTO v_who FROM org_members m
        WHERE m.org_grn = OLD.org_grn
          AND CASE WHEN v_page.above IS NULL THEN m.role = 'owner'
                   ELSE m.user_grn IN (SELECT c.user_grn FROM cowork_managers(v_page.above) c) END
        ORDER BY m.suspended_at IS NOT NULL, m.created_at, m.user_grn
        LIMIT 1;
        IF v_who IS NULL THEN
            SELECT s.recipient_grn INTO v_who FROM cowork_shares s
            WHERE s.node_id = v_page.above AND s.role = 'manage'
            ORDER BY s.shared_at, s.recipient_grn
            LIMIT 1;
        END IF;
        CONTINUE WHEN v_who IS NULL;
        INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by)
        VALUES (v_page.id, v_who, 'manage', OLD.org_grn)
        ON CONFLICT (node_id, recipient_grn) DO UPDATE SET role = 'manage';
    END LOOP;
    RETURN NULL;
END
$$;

ALTER TABLE cowork_shares
    DROP CONSTRAINT cowork_shares_page_only_check,
    DROP CONSTRAINT cowork_shares_node_recipient_key,
    DROP COLUMN page_only,
    ADD CONSTRAINT cowork_shares_node_id_recipient_grn_key UNIQUE (node_id, recipient_grn);

DROP TRIGGER cowork_shares_end_with_instance ON instances;
DROP FUNCTION cowork_shares_end_with_instance();
DROP TRIGGER cowork_shares_end_with_declaration ON bot_declarations;
DROP TRIGGER cowork_shares_end_with_deleted_declaration ON bot_declarations;
DROP TRIGGER cowork_shares_end_with_bot ON bots;
DROP TRIGGER cowork_shares_end_with_registration ON registered_bots;
DROP TRIGGER cowork_shares_end_with_deleted_registration ON registered_bots;
DROP FUNCTION cowork_shares_end_with_bot();
DROP FUNCTION cowork_name(text);
DROP VIEW cowork_parties;

DELETE FROM cowork_notices WHERE comment_id IS NOT NULL;
DROP INDEX cowork_notices_page_key;
DROP INDEX cowork_notices_comment_key;
DROP INDEX cowork_notices_bot_idx;
DROP INDEX cowork_notices_node_idx;
DROP INDEX cowork_notices_copy_idx;
ALTER TABLE cowork_notices
    DROP CONSTRAINT cowork_notices_kind_check,
    DROP CONSTRAINT cowork_notices_told_check,
    DROP CONSTRAINT cowork_notices_place_check,
    DROP CONSTRAINT cowork_notices_pkey,
    DROP COLUMN copy_id,
    DROP COLUMN comment_id,
    DROP COLUMN bot_grn,
    DROP COLUMN read_at,
    ALTER COLUMN node_id SET NOT NULL,
    ALTER COLUMN user_grn SET NOT NULL,
    ADD PRIMARY KEY (node_id, user_grn),
    ADD CONSTRAINT cowork_notices_id_key UNIQUE (id),
    ADD CONSTRAINT cowork_notices_kind_check CHECK (kind IN ('mentioned', 'assigned', 'review', 'done'));

DROP TABLE cowork_tasks_unread;
DROP TABLE cowork_task_laters;
DROP TABLE cowork_task_people;
DROP TABLE cowork_tasks;
-- Their bytes leave the count of each page with them.
DELETE FROM cowork_questions;
DELETE FROM cowork_task_moves;
DROP TABLE cowork_answers;
DROP TABLE cowork_questions;
DROP TABLE cowork_task_moves;
