LOCK TABLE bots, bot_declarations, registered_bots IN SHARE MODE;

DROP TRIGGER registered_bots_bot_identifier ON registered_bots;

CREATE OR REPLACE VIEW cowork_parties AS
    SELECT m.org_grn, u.grn, u.nickname AS name, false AS bot, NULL::text AS owner_grn, m.suspended_at IS NULL AS active
    FROM org_members m JOIN users u ON u.grn = m.user_grn
    UNION ALL
    SELECT b.org_grn, b.grn, b.name, true, b.owner_grn, b.state = 'active' FROM registered_bots b
    UNION ALL
    SELECT b.org_grn, b.grn, coalesce(b.name, ''), true, NULL, true FROM bots b
    UNION ALL
    SELECT i.org_grn, 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id, d.name, true, NULL, true
    FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
    WHERE i.org_grn IS NOT NULL AND d.kind = 'Bot' AND NOT d.tombstoned
      AND NOT EXISTS (SELECT 1 FROM bots b WHERE b.grn = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id);

CREATE OR REPLACE FUNCTION bot_identifier_free(p_org text, p_id text)
 RETURNS void
 LANGUAGE plpgsql
AS $function$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('bot ' || p_org || '/' || p_id, 0));
    IF EXISTS (SELECT 1 FROM bots WHERE grn_org(grn) = p_org AND grn_id(grn) = p_id)
       AND EXISTS (SELECT 1 FROM bot_declarations
                   WHERE grn_org(instance_grn) = p_org AND id = p_id) THEN
        RAISE EXCEPTION 'bot % of % is held by a bot record and a declaration', p_id, p_org
            USING ERRCODE = 'unique_violation';
    END IF;
END
$function$;

CREATE OR REPLACE FUNCTION bot_identifier_held()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    IF TG_TABLE_NAME = 'bots' THEN
        PERFORM bot_identifier_free(grn_org(NEW.grn), grn_id(NEW.grn));
    ELSE
        PERFORM bot_identifier_free(grn_org(NEW.instance_grn), NEW.id);
    END IF;
    RETURN NULL;
END
$function$;

CREATE OR REPLACE FUNCTION policy_bot_link_state(p_id text)
 RETURNS TABLE(worker boolean, owner text)
 LANGUAGE sql
 STABLE
AS $function$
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
$function$;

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

CREATE OR REPLACE FUNCTION bot_mail_org(bot text)
 RETURNS text
 LANGUAGE sql
 STABLE STRICT
AS $function$
    SELECT b.org_grn FROM registered_bots b WHERE b.grn = bot AND b.state = 'active'
    UNION ALL
    SELECT i.org_grn FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
    WHERE grn_type(bot) = 'bot' AND d.id = grn_id(bot) AND d.kind = 'Bot' AND NOT d.tombstoned
      AND grn_org(bot) = grn_id(i.org_grn)
    LIMIT 1
$function$;

CREATE OR REPLACE FUNCTION cowork_name(p_grn text)
 RETURNS text
 LANGUAGE sql
 STABLE
AS $function$
    SELECT coalesce(
        (SELECT u.nickname FROM users u WHERE u.grn = p_grn),
        (SELECT b.name FROM registered_bots b WHERE b.grn = p_grn),
        (SELECT b.name FROM bots b WHERE b.grn = p_grn),
        (SELECT d.name FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
         WHERE grn_type(p_grn) = 'bot' AND d.id = grn_id(p_grn) AND d.kind = 'Bot'
           AND grn_id(i.org_grn) = grn_org(p_grn)
         LIMIT 1), '')
$function$;

CREATE OR REPLACE FUNCTION cowork_shares_end_with_instance()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));
    DELETE FROM cowork_shares s USING bot_declarations d
    WHERE d.instance_grn = OLD.grn AND d.kind = 'Bot'
      AND s.recipient_grn = 'grn:' || grn_id(OLD.org_grn) || '/iam/bot/' || d.id
      AND NOT EXISTS (SELECT 1 FROM bots b WHERE b.grn = s.recipient_grn);
    RETURN OLD;
END
$function$;

CREATE OR REPLACE FUNCTION bot_switch_off_clear_declaration()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM bot_switch_offs WHERE bot_grn =
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$function$;

CREATE OR REPLACE FUNCTION bot_mail_clear_declaration()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    v_row bot_declarations;
    v_bot text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        v_bot := 'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
        DELETE FROM registered_bot_mail WHERE bot_grn = v_bot OR from_bot_grn = v_bot;
    END IF;
    RETURN NULL;
END
$function$;

DROP VIEW placed_bots;
DROP FUNCTION bot_is(text, text);
DROP TABLE bot_identifier_conflicts;
DROP TABLE bot_identifiers;
