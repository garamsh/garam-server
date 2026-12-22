-- An identifier names one bot of an organization, for good.
--
-- Three tables hold a bot under grn:<org>/iam/bot/<id>:
-- bot_declarations a bot placed on a cluster, registered_bots a
-- personal bot registered with the organization, and bots a bot an
-- operator runs.
-- bot_identifiers keeps which of them an identifier is of. Each table
-- takes the identifier as its row is written, so a second row anywhere
-- is refused, and nothing gives one back: what a deleted bot left under
-- its GRN is no later bot's.
--
-- placed_bots is the one place that answers a declared bot: a live
-- declaration whose identifier is a declared bot's. Every reader below
-- and in the queries reads it.
--
-- What this does to stored rows: bot_identifiers is filled from the
-- three tables and from what deleted bots left. A row whose identifier
-- is another kind's is kept as it is, answers as no bot, and is written
-- to bot_identifier_conflicts; the bot tokens of such a declaration are
-- deleted. No row makes this fail.
--
-- The three tables take no write until this commits. A lock that is not
-- had in 5 seconds is given up, so that nobody queues behind the wait,
-- and asked for again, 12 times in all. A run that ends without them,
-- or without a later lock, is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE bots, bot_declarations, registered_bots IN SHARE ROW EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

CREATE TABLE bot_identifiers (
    grn      text PRIMARY KEY CHECK (grn LIKE 'grn:%/iam/bot/%'),
    kind     text NOT NULL CHECK (kind IN ('declared', 'registered', 'recorded')),
    taken_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE bot_identifier_conflicts (
    grn          text NOT NULL REFERENCES bot_identifiers (grn),
    -- What the row that may not have the identifier is.
    claimed_as   text NOT NULL CHECK (claimed_as IN ('declared', 'recorded')),
    instance_grn text,
    found_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (grn, claimed_as)
);

INSERT INTO bot_identifiers (grn, kind) SELECT grn, 'registered' FROM registered_bots;

-- An identifier garam draws for a registration is a registration's,
-- also where its row went with its owner's membership.
CREATE TEMP TABLE named_bots ON COMMIT DROP AS
SELECT DISTINCT 'grn:' || grn_org(instance_grn) || '/iam/bot/' || id AS grn FROM bot_declarations;
DO $$
DECLARE
    v_source text[];
BEGIN
    FOREACH v_source SLICE 1 IN ARRAY ARRAY[
        ['group_members', 'member_grn'],
        ['project_members', 'member_grn'],
        ['org_messages', 'sender_grn'],
        ['org_messages', 'recipient_grn'],
        ['org_chat_reads', 'reader_grn'],
        ['bot_chat_turns', 'bot_grn'],
        ['org_presence', 'participant_grn'],
        ['org_work_items', 'assignee_grn'],
        ['org_work_items', 'given_by_grn'],
        ['bot_switch_offs', 'bot_grn'],
        ['connection_allowed_bots', 'bot_grn'],
        ['registered_bot_mail', 'bot_grn'],
        ['registered_bot_mail', 'from_bot_grn'],
        ['cowork_shares', 'recipient_grn'],
        ['cowork_nodes', 'author_grn'],
        ['cowork_nodes', 'editor_grn'],
        ['cowork_node_versions', 'editor_grn'],
        ['cowork_changes', 'by_grn'],
        ['cowork_comments', 'author_grn'],
        ['cowork_copies', 'editor_grn'],
        ['cowork_room_members', 'member_grn'],
        ['cowork_room_messages', 'sender_grn'],
        ['cowork_notices', 'bot_grn'],
        ['cowork_notices', 'by_grn'],
        ['cowork_task_people', 'who_grn'],
        ['cowork_task_moves', 'by_grn'],
        ['product_processes', 'owner_grn'],
        ['store_orders', 'for_grn'],
        ['audit_change_events', 'subject_grn'],
        ['audit_connection_tokens', 'bot_grn'],
        ['audit_credential_events', 'subject_grn'],
        ['audit_send_events', 'sender_grn'],
        ['audit_send_events', 'recipient_grn']
    ] LOOP
        EXECUTE format($q$INSERT INTO named_bots SELECT DISTINCT %2$I FROM %1$I
            WHERE %2$I LIKE 'grn:%%/iam/bot/%%' AND %2$I NOT LIKE 'grn:root/%%'$q$, v_source[1], v_source[2]);
    END LOOP;
END
$$;
INSERT INTO bot_identifiers (grn, kind)
SELECT DISTINCT grn, 'registered' FROM named_bots WHERE grn ~ '/iam/bot/reg-[0-9a-f]{16}$'
ON CONFLICT (grn) DO NOTHING;

INSERT INTO bot_identifiers (grn, kind) SELECT grn, 'recorded' FROM bots
ON CONFLICT (grn) DO NOTHING;
INSERT INTO bot_identifiers (grn, kind)
SELECT 'grn:' || grn_org(instance_grn) || '/iam/bot/' || id, 'declared' FROM bot_declarations
ON CONFLICT (grn) DO NOTHING;
-- A declaration that went with its instance left its identifier in
-- bot_declaration_ids, with no organization.
INSERT INTO bot_identifiers (grn, kind)
SELECT DISTINCT n.grn, 'declared' FROM named_bots n JOIN bot_declaration_ids d ON d.id = split_part(n.grn, '/', 4)
ON CONFLICT (grn) DO NOTHING;

INSERT INTO bot_identifier_conflicts (grn, claimed_as, instance_grn)
SELECT b.grn, 'declared', d.instance_grn
FROM bot_declarations d JOIN bot_identifiers b ON b.grn = 'grn:' || grn_org(d.instance_grn) || '/iam/bot/' || d.id
WHERE b.kind <> 'declared'
UNION ALL
SELECT b.grn, 'recorded', NULL FROM bots r JOIN bot_identifiers b ON b.grn = r.grn WHERE b.kind <> 'recorded';

DELETE FROM bot_tokens t USING bot_identifier_conflicts c
WHERE c.claimed_as = 'declared' AND c.instance_grn = t.instance_grn AND split_part(c.grn, '/', 4) = t.declaration_id;

-- Whether the identifier of a bot is one of the kind.
CREATE FUNCTION bot_is(p_grn text, p_kind text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM bot_identifiers WHERE grn = p_grn AND kind = p_kind)
$$;

CREATE VIEW placed_bots AS
SELECT b.grn, i.org_grn, d.id, d.instance_grn, i.name AS instance_name, d.namespace, d.name
FROM bot_declarations d
    JOIN instances i ON i.grn = d.instance_grn
    JOIN bot_identifiers b ON b.grn = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id AND b.kind = 'declared'
WHERE d.kind = 'Bot' AND NOT d.tombstoned;

CREATE OR REPLACE FUNCTION bot_identifier_held()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    v_grn  text;
    v_was  text;
    v_kind text;
BEGIN
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        v_kind := 'declared';
        v_grn := 'grn:' || grn_org(NEW.instance_grn) || '/iam/bot/' || NEW.id;
        IF TG_OP = 'UPDATE' THEN
            v_was := 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id;
        END IF;
    ELSE
        v_kind := CASE TG_TABLE_NAME WHEN 'registered_bots' THEN 'registered' ELSE 'recorded' END;
        v_grn := NEW.grn;
        IF TG_OP = 'UPDATE' THEN
            v_was := OLD.grn;
        END IF;
    END IF;
    IF v_grn = v_was THEN
        RETURN NULL;
    END IF;
    IF v_kind <> 'registered' AND starts_with(grn_id(v_grn), 'reg-') THEN
        RAISE EXCEPTION 'a bot''s identifier that begins with reg- is garam''s to draw'
            USING ERRCODE = 'unique_violation', CONSTRAINT = 'bot_identifiers_pkey';
    END IF;
    INSERT INTO bot_identifiers (grn, kind) VALUES (v_grn, v_kind);
    RETURN NULL;
END
$function$;

CREATE OR REPLACE FUNCTION policy_bot_link_state(p_id text)
 RETURNS TABLE(worker boolean, owner text)
 LANGUAGE sql
 STABLE
AS $function$
    SELECT
        EXISTS (SELECT 1 FROM bots WHERE grn = p_id AND bot_is(grn, 'recorded'))
        OR EXISTS (SELECT 1 FROM placed_bots WHERE id = split_part(p_id, '/', 4) AND grn = p_id)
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

CREATE OR REPLACE FUNCTION bot_mail_org(bot text)
 RETURNS text
 LANGUAGE sql
 STABLE STRICT
AS $function$
    SELECT b.org_grn FROM registered_bots b WHERE b.grn = bot AND b.state = 'active'
    UNION ALL
    SELECT p.org_grn FROM placed_bots p
    WHERE grn_type(bot) = 'bot' AND p.id = grn_id(bot) AND p.grn = bot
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
           AND bot_is(p_grn, 'declared')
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
      AND bot_is(s.recipient_grn, 'declared')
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
        DELETE FROM bot_switch_offs
        WHERE bot_grn = 'grn:' || grn_org(v_row.instance_grn) || '/iam/bot/' || v_row.id
          AND bot_is(bot_grn, 'declared');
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
        IF bot_is(v_bot, 'declared') THEN
            DELETE FROM registered_bot_mail WHERE bot_grn = v_bot OR from_bot_grn = v_bot;
        END IF;
    END IF;
    RETURN NULL;
END
$function$;

CREATE CONSTRAINT TRIGGER registered_bots_bot_identifier
    AFTER INSERT OR UPDATE OF grn ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_identifier_held();

DROP FUNCTION bot_identifier_free(text, text);

CREATE OR REPLACE VIEW cowork_parties AS
    SELECT m.org_grn, u.grn, u.nickname AS name, false AS bot, NULL::text AS owner_grn, m.suspended_at IS NULL AS active
    FROM org_members m JOIN users u ON u.grn = m.user_grn
    UNION ALL
    SELECT b.org_grn, b.grn, b.name, true, b.owner_grn, b.state = 'active' FROM registered_bots b
    UNION ALL
    SELECT b.org_grn, b.grn, coalesce(b.name, ''), true, NULL, true FROM bots b
    WHERE bot_is(b.grn, 'recorded')
    UNION ALL
    SELECT p.org_grn, p.grn, p.name, true, NULL, true FROM placed_bots p;

-- What the policy service holds of a bot in conflict is written again.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT t, c.grn FROM bot_identifier_conflicts c, unnest(ARRAY['Iam::Bot', 'Iam::BotLink']) AS t
WHERE (SELECT enabled FROM policy_feed)
GROUP BY t, c.grn
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1,
    set_aside_code = NULL, set_aside_reason = NULL, set_aside_at = NULL;
