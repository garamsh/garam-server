-- A bot holds what it does through role links, as a person does, and no
-- system policy grants a bot anything (ADR-0351). Each live bot is
-- linked to the worker role in its organization: a bot of the
-- organization, a declaration placed and not tombstoned, or an active
-- registration. The member who registered a bot is linked to the owner
-- role on that bot, from the moment the registration is requested to
-- the moment its row goes. The outbox gains one mark kind for both,
-- `Iam::BotLink`, whose id is the bot's GRN, and
-- policy_bot_link_state answers what a delivery writes for it.
--
-- A registered bot is an `Iam::Bot` from its request onwards, and no
-- longer only while it is active, so the policy service can decide its
-- owner's questions about it whatever its state. A registration that
-- is not active holds no worker link, so as a principal it does
-- nothing.
--
-- What this does to stored rows: policy_outbox keeps every mark and
-- its two CHECKs only widen. bots, bot_declarations and registered_bots are
-- read and not written. A feed that is already on marks each bot's
-- links and each registered bot that is not active, below, so each
-- existing registration's owner is given the owner link and each live
-- bot its worker link.

-- The three tables are locked before policy_outbox, the order a writer
-- of them takes (its row, then the mark its trigger writes) and `garam
-- policy-feed start` takes (postgres.go lockSources).
LOCK TABLE bots, bot_declarations, registered_bots IN SHARE MODE;

ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_entity_type_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_entity_type_check
    CHECK (entity_type IN ('Iam::Org', 'Iam::OrgMembers', 'Iam::Team', 'Iam::Project',
                           'Iam::User', 'Iam::Bot', 'Iam::Operator', 'Iam::RoleLink',
                           'Iam::ScopedRoleLink', 'Iam::Supervisor', 'Iam::Installation',
                           'Iam::Instance', 'Iam::BotLink'));

-- A bot's links, like a member's, may be set aside when the policy
-- service refuses them for good.
ALTER TABLE policy_outbox DROP CONSTRAINT policy_outbox_set_aside_check;

ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_set_aside_check CHECK (
    (set_aside_code IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_reason IS NULL) = (set_aside_at IS NULL)
    AND (set_aside_at IS NULL
         OR entity_type IN ('Iam::RoleLink', 'Iam::ScopedRoleLink', 'Iam::BotLink')));

-- policy_bot_link_state answers one row for any bot: whether it is
-- live, and who registered it while its registration is kept. A bot no
-- table holds reads as neither, which is the removal of both links.
CREATE FUNCTION policy_bot_link_state(p_id text) RETURNS TABLE (worker boolean, owner text)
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

-- A bot's links change when a row of it is written or goes, when a
-- declaration is tombstoned, and when a registration becomes active or
-- stops being active. The declaration's bot is named off the instance's
-- GRN, as policy_outbox_track_bot names it.
CREATE FUNCTION policy_outbox_track_bot_link() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row jsonb;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF v_row->>'kind' = 'Bot' THEN
            PERFORM policy_outbox_mark('Iam::BotLink',
                'grn:' || split_part(split_part(v_row->>'instance_grn', '/', 1), ':', 2)
                || '/iam/bot/' || (v_row->>'id'));
        END IF;
    ELSE
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn');
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_bot_links
    AFTER INSERT OR DELETE ON bots
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_bot_link();

CREATE TRIGGER policy_outbox_bot_declaration_links
    AFTER INSERT OR DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_bot_link();

CREATE TRIGGER policy_outbox_registered_bot_links
    AFTER INSERT OR DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_bot_link();

CREATE TRIGGER policy_outbox_registered_bot_links_state
    AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW
    WHEN ((NEW.state = 'active') <> (OLD.state = 'active'))
    EXECUTE FUNCTION policy_outbox_track_bot_link();

-- A registered bot's entity is written when its row is and goes when
-- its row does; its state no longer changes it.
DROP TRIGGER policy_outbox_registered_bots ON registered_bots;
DROP TRIGGER policy_outbox_registered_bots_deleted ON registered_bots;

CREATE OR REPLACE FUNCTION policy_outbox_track_registered_bot() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        PERFORM policy_outbox_mark('Iam::Bot', OLD.grn);
    ELSE
        PERFORM policy_outbox_mark('Iam::Bot', NEW.grn);
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER policy_outbox_registered_bots
    AFTER INSERT OR DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION policy_outbox_track_registered_bot();

-- policy_entity_state answers a registered bot in every state.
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

-- A feed that is already on: each registration that is not active
-- becomes an entity, and every bot's links are marked.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT t, id FROM (
    SELECT 'Iam::Bot' AS t, grn AS id FROM registered_bots WHERE state <> 'active'
    UNION ALL SELECT 'Iam::BotLink', grn FROM registered_bots
    UNION ALL SELECT 'Iam::BotLink', grn FROM bots
    UNION ALL SELECT 'Iam::BotLink',
        'grn:' || split_part(split_part(instance_grn, '/', 1), ':', 2) || '/iam/bot/' || id
        FROM bot_declarations
        WHERE kind = 'Bot' AND NOT tombstoned
) live
WHERE (SELECT enabled FROM policy_feed)
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1;
