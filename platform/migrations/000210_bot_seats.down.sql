-- Every seat, its words and what is asked or applied for by a seat is
-- lost, and so is every registration of a member who left, with its
-- mail, which the schema of before has no place for. Whose the memory
-- of a bot with no registration is, is not known any more.
SET LOCAL lock_timeout = '5s';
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
