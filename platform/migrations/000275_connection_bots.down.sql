-- What this loses: who was given which connection, and which of them
-- waits for a press. A bot a connection was taken from is given tokens
-- of it again by the list alone, and one set to `ask` asks nothing.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER connection_bots_of_bot_deleted ON bots;
DROP TRIGGER connection_bots_of_declaration_gone ON bot_declarations;
DROP FUNCTION connection_bots_of_bot_deleted();
DROP FUNCTION connection_bots_of_declaration_gone();

DROP TRIGGER org_change_of_row ON bot_answerers;
DROP TRIGGER org_change_of_row ON connection_bots;

CREATE OR REPLACE FUNCTION org_change_values(r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'role', r -> 'role',
        'roles', r -> 'roles',
        'state', coalesce(r -> 'state', r -> 'status'),
        'on', r -> 'switched_on',
        'version', r -> 'version',
        'name', r -> 'name',
        'place', coalesce(r -> 'parent_grn', r -> 'resource_grn')))
$$;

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
            SELECT 'app_connection', c.name, '' FROM connection_allowed_bots c WHERE c.org_grn = OLD.org_grn AND c.bot_grn = OLD.grn
        ), gone AS (
            DELETE FROM bot_seat_rights r
            WHERE r.seat_grn = OLD.seat_grn AND r.from_bot
              AND NOT EXISTS (SELECT 1 FROM had h WHERE (h.kind, h.resource, h.role) = (r.kind, r.resource, r.role))
        )
        INSERT INTO bot_seat_rights (seat_grn, kind, resource, role, from_bot)
        SELECT OLD.seat_grn, h.kind, h.resource, h.role, true FROM had h
        ON CONFLICT (seat_grn, kind, resource, role) DO NOTHING;
        UPDATE bot_seats SET unread_bot = OLD.grn WHERE grn = OLD.seat_grn;
    END IF;
    DELETE FROM connection_allowed_bots WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    DELETE FROM bot_seat_roles WHERE bot_grn = OLD.grn;
    RETURN CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
END
$$;

ALTER TABLE bot_seat_rights DROP COLUMN value;
DROP TABLE connection_bots;
