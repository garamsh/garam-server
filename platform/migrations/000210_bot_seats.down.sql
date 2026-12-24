-- Every seat, its words and what is asked or applied for by a seat is
-- lost, and so is every registration of a member who left, with its
-- mail, which the schema of before has no place for. Whose the memory
-- of a bot with no registration is, is not known any more. The bot of a
-- seat made after this is written to by its registration's address: what
-- its team named it by, as its contact and as who holds or receives the
-- team's mail, is the seat's and leads to no bot.
SET LOCAL lock_timeout = '5s';
DROP TRIGGER bot_seat_teams_follow ON group_members;
DROP FUNCTION bot_seat_teams_follow();
DROP TRIGGER team_mail_clear_seat ON bot_seats;
CREATE OR REPLACE FUNCTION team_mail_clear_row() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_bot text;
BEGIN
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
            v_bot := 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id;
            IF bot_is(v_bot, 'declared') THEN
                PERFORM team_mail_clear(v_bot);
            END IF;
        END IF;
    ELSE
        PERFORM team_mail_clear(OLD.grn);
        IF TG_TABLE_NAME = 'registered_bots' THEN
            -- It held and received by its seat's address.
            PERFORM team_mail_clear(replace(OLD.grn, '/iam/bot/reg-', '/iam/seat/'));
        END IF;
    END IF;
    RETURN NULL;
END
$$;
DROP VIEW team_mail_read;
CREATE VIEW team_mail_read AS
SELECT m.id, m.org_grn, m.team_grn, coalesce(g.name, m.team_name)::text AS team_name, m.direction,
       coalesce(m.writer_grn, '')::text AS writer_grn,
       coalesce(wu.nickname, '')::text AS writer_person_name,
       coalesce(wb.name, wp.name, '')::text AS writer_bot_name,
       coalesce(wm.user_grn, wb.owner_grn, wp.org_grn, '')::text AS writer_owner,
       m.by_garam, coalesce(m.for_grn, '')::text AS for_grn, coalesce(m.in_reply_to, '')::text AS in_reply_to, m.created_at,
       coalesce(m.received, '')::text AS received,
       coalesce(m.via_grn, '')::text AS via_grn, coalesce(m.via_contact, '')::text AS via_contact,
       (m.via_grn IS NOT NULL AND team_contact_receives(m.via_grn, m.via_contact))::boolean AS via_receives,
       coalesce(vb.owner_grn, '')::text AS via_owner,
       coalesce(m.holder_grn, '')::text AS holder_grn, coalesce(hu.nickname, '')::text AS holder_person_name,
       coalesce(hb.name, hp.name, '')::text AS holder_bot_name,
       m.held_at, m.answered_at, m.taken_at
FROM team_mail m
    LEFT JOIN groups g ON g.grn = m.team_grn
    LEFT JOIN org_members wm ON wm.org_grn = m.org_grn AND wm.user_grn = m.writer_grn
    LEFT JOIN users wu ON wu.grn = m.writer_grn
    LEFT JOIN registered_bots wb ON wb.org_grn = m.org_grn AND wb.grn = m.writer_grn AND wb.state = 'active'
    LEFT JOIN placed_bots wp ON wp.org_grn = m.org_grn AND wp.grn = m.writer_grn AND wp.id = grn_id(m.writer_grn)
    LEFT JOIN registered_bots vb ON vb.org_grn = m.org_grn AND m.via_contact LIKE 'grn:%/iam/seat/%'
        AND vb.grn = replace(m.via_contact, '/iam/seat/', '/iam/bot/reg-')
    LEFT JOIN users hu ON hu.grn = m.holder_grn
    LEFT JOIN registered_bots hb ON hb.org_grn = m.org_grn AND m.holder_grn LIKE 'grn:%/iam/seat/%'
        AND hb.grn = replace(m.holder_grn, '/iam/seat/', '/iam/bot/reg-')
    LEFT JOIN placed_bots hp ON hp.org_grn = m.org_grn AND hp.grn = m.holder_grn AND hp.id = grn_id(m.holder_grn);
CREATE OR REPLACE FUNCTION team_contact_receives(p_group text, p_contact text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM groups g
            JOIN group_members gm ON gm.group_grn = g.grn
            JOIN org_members m ON m.org_grn = g.org_grn AND m.user_grn = gm.member_grn
        WHERE g.grn = p_group AND gm.member_grn = p_contact AND m.suspended_at IS NULL
    ) OR EXISTS (
        SELECT 1 FROM groups g
            JOIN group_members gm ON gm.group_grn = g.grn
            JOIN placed_bots p ON p.org_grn = g.org_grn AND p.grn = gm.member_grn
        WHERE g.grn = p_group AND gm.member_grn = p_contact AND p.id = grn_id(p_contact)
          AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = p_contact)
    ) OR EXISTS (
        SELECT 1 FROM groups g
            JOIN registered_bots b ON b.org_grn = g.org_grn
            JOIN org_members m ON m.org_grn = b.org_grn AND m.user_grn = b.owner_grn
            JOIN group_members gb ON gb.group_grn = g.grn AND gb.member_grn = b.grn
            JOIN group_members go ON go.group_grn = g.grn AND go.member_grn = b.owner_grn
        WHERE g.grn = p_group AND p_contact LIKE 'grn:%/iam/seat/%'
          AND b.grn = replace(p_contact, '/iam/seat/', '/iam/bot/reg-')
          AND b.state = 'active' AND m.suspended_at IS NULL
          AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = b.grn)
    )
$$;
DROP INDEX registered_bots_seat_idx;

DROP TRIGGER bot_seats_of_member ON org_members;
DROP FUNCTION bot_seats_of_member();
DROP TRIGGER bot_seat_follow_deleted ON registered_bots;
DROP TRIGGER bot_seat_follow_changed ON registered_bots;
DROP TRIGGER bot_seat_follow_made ON registered_bots;
DROP FUNCTION bot_seat_follow();

CREATE OR REPLACE FUNCTION contact_intro_clear() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'org_members' THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.user_grn;
    ELSIF TG_TABLE_NAME = 'groups' THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.grn;
    ELSIF TG_TABLE_NAME = 'registered_bots' THEN
        IF TG_OP = 'DELETE' OR NEW.state = 'ended' THEN
            DELETE FROM contact_intros WHERE org_grn = OLD.org_grn
                AND entry_grn = replace(OLD.grn, '/iam/bot/reg-', '/iam/seat/');
        END IF;
    ELSIF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
        DELETE FROM contact_intros
        WHERE org_grn = 'grn:root/iam/org/' || grn_org(OLD.instance_grn)
          AND entry_grn = 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id
          AND bot_is(entry_grn, 'declared');
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER contact_intro_clear_registration AFTER DELETE OR UPDATE OF state ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();

DROP FUNCTION bot_seat_let_go(text);
DROP FUNCTION bot_seat_of_registration(text);
DROP FUNCTION bot_seat_in_step(text);
DROP FUNCTION bot_seats_held(text, text);

CREATE OR REPLACE FUNCTION policy_document_restrict_state(p_id text)
 RETURNS TABLE(listed boolean, home_bot text, home_owner text)
 LANGUAGE sql
 STABLE
AS $function$
    SELECT n.listed_only,
           CASE WHEN m.id IS NOT NULL THEN n.author_grn END,
           CASE WHEN m.id IS NOT NULL THEN (SELECT r.owner_grn FROM registered_bots r WHERE r.grn = n.author_grn) END
    FROM cowork_nodes n
        LEFT JOIN cowork_nodes m ON m.id = n.parent_id AND m.reserved = 'memory'
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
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

DROP TRIGGER bot_memory_clear ON bot_memory_owners;
DROP FUNCTION bot_memory_clear();
DROP TABLE bot_memory_owners;

DELETE FROM registered_bots b
WHERE NOT EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = b.org_grn AND m.user_grn = b.owner_grn);
DROP INDEX registered_bots_person_idx;
ALTER TABLE registered_bots
    DROP COLUMN seat_grn,
    DROP COLUMN job,
    DROP CONSTRAINT registered_bots_org_grn_fkey,
    DROP CONSTRAINT registered_bots_owner_grn_fkey,
    ADD CONSTRAINT registered_bots_org_grn_owner_grn_fkey FOREIGN KEY (org_grn, owner_grn)
        REFERENCES org_members (org_grn, user_grn) ON DELETE CASCADE;

DROP TABLE bot_seat_moves;
DROP TABLE bot_seat_teams;
DROP TABLE bot_seat_requests;
DROP TABLE bot_seat_terms;
DROP TABLE bot_seats;
