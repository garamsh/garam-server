-- Which connections each bot was given, and whether its calls of one go
-- at once or wait (ADR-0477 decision 4). The allow list still says which
-- bots may have one.
--
-- What this does to stored rows: each bot a list names, and each live
-- bot of an organization whose list says every bot, is given that
-- connection with `allow`, so what worked goes on working.
SET LOCAL lock_timeout = '5s';

CREATE TABLE connection_bots (
    org_grn text NOT NULL,
    name    text NOT NULL,
    bot_grn text NOT NULL,
    value   text NOT NULL CHECK (value IN ('allow', 'ask')),
    -- Who set it; NULL where this migration or a seat's approval did.
    set_by  text,
    set_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, name, bot_grn),
    FOREIGN KEY (org_grn, name) REFERENCES connections (org_grn, name) ON DELETE CASCADE,
    CHECK (grn_org(bot_grn) = grn_id(org_grn))
);
CREATE INDEX connection_bots_of_bot ON connection_bots (org_grn, bot_grn);

INSERT INTO connection_bots (org_grn, name, bot_grn, value)
SELECT a.org_grn, a.name, a.bot_grn, 'allow' FROM connection_allowed_bots a
UNION
SELECT c.org_grn, c.name, b.grn, 'allow'
FROM connections c
JOIN (SELECT org_grn, grn FROM bots
      UNION SELECT org_grn, grn FROM placed_bots
      UNION SELECT org_grn, grn FROM registered_bots WHERE state = 'active') b ON b.org_grn = c.org_grn
WHERE c.allow_all_bots;

-- The value a seat's list keeps for the seat's next bot.
ALTER TABLE bot_seat_rights ADD COLUMN value text CHECK (value IN ('allow', 'ask'));

-- As migration 000211 has it, and keeping the value of each connection
-- the bot was given.
CREATE OR REPLACE FUNCTION bot_seat_rights_keep() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM bot_seats s JOIN orgs o ON o.grn = s.org_grn WHERE s.grn = OLD.seat_grn) THEN
        WITH had AS (
            SELECT 'team' AS kind, m.group_grn AS resource, '' AS role FROM group_members m WHERE m.member_grn = OLD.grn
            UNION ALL
            SELECT 'project', m.project_grn, '' FROM project_members m WHERE m.member_grn = OLD.grn
            UNION ALL
            SELECT 'page', s.node_id::text, s.role FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
            WHERE s.recipient_grn = OLD.grn AND NOT s.page_only AND n.org_grn = OLD.org_grn
            UNION ALL
            -- What the bot was given, and not what a list allows it, so
            -- that the seat's next bot gets no more than this one had.
            SELECT 'app_connection', c.name, '' FROM connection_bots c WHERE c.org_grn = OLD.org_grn AND c.bot_grn = OLD.grn
        ), gone AS (
            DELETE FROM bot_seat_rights r
            WHERE r.seat_grn = OLD.seat_grn AND r.from_bot
              AND NOT EXISTS (SELECT 1 FROM had h WHERE (h.kind, h.resource, h.role) = (r.kind, r.resource, r.role))
        )
        INSERT INTO bot_seat_rights (seat_grn, kind, resource, role, from_bot)
        SELECT OLD.seat_grn, h.kind, h.resource, h.role, true FROM had h
        ON CONFLICT (seat_grn, kind, resource, role) DO NOTHING;
        UPDATE bot_seat_rights r SET value = c.value FROM connection_bots c
        WHERE r.seat_grn = OLD.seat_grn AND r.kind = 'app_connection'
          AND c.org_grn = OLD.org_grn AND c.bot_grn = OLD.grn AND c.name = r.resource;
        UPDATE bot_seats SET unread_bot = OLD.grn WHERE grn = OLD.seat_grn;
    END IF;
    DELETE FROM connection_allowed_bots WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    DELETE FROM connection_bots WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    DELETE FROM bot_seat_roles WHERE bot_grn = OLD.grn;
    RETURN CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
END
$$;

-- A bot of a cluster that is gone keeps no connection: its declaration
-- is gone or a tombstone, or its row is deleted. A registration that
-- ends is bot_seat_rights_keep's.
CREATE FUNCTION connection_bots_of_declaration_gone() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM connection_bots WHERE bot_grn =
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER connection_bots_of_declaration_gone
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION connection_bots_of_declaration_gone();

CREATE FUNCTION connection_bots_of_bot_deleted() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM connection_bots WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    RETURN NULL;
END
$$;
CREATE TRIGGER connection_bots_of_bot_deleted AFTER DELETE ON bots
    FOR EACH ROW EXECUTE FUNCTION connection_bots_of_bot_deleted();

-- A change of a bot's value and of who answers for it is a row of
-- org_changes, as every other change of the organization.
CREATE OR REPLACE FUNCTION org_change_values(r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'role', r -> 'role',
        'roles', r -> 'roles',
        'state', coalesce(r -> 'state', r -> 'status', r -> 'value'),
        'on', r -> 'switched_on',
        'version', r -> 'version',
        'name', r -> 'name',
        'place', coalesce(r -> 'parent_grn', r -> 'resource_grn')))
$$;
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON connection_bots
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('name', 'bot_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_answerers
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('bot_grn', 'person_grn');
