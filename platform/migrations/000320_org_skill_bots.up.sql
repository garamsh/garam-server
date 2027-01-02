-- The bots an organization's skill names by themselves, beside the
-- teams (garam ADR-0523). A name goes with the bot and is not put back:
-- a bot declared again under a GRN a tombstone freed, or seated again,
-- is given nothing that was given before.
--
-- What this does to stored rows: every skill names no bot.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_skills ADD COLUMN bots text[] NOT NULL DEFAULT '{}';

-- A bot in a seat is named as long as it is in that seat, as what its
-- owner accepted is kept (org_skill_acceptances_end). Its registration
-- ending empties the seat.
CREATE FUNCTION org_skills_unseat() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE org_skills SET bots = array_remove(bots, OLD.bot_grn)
    WHERE org_grn = OLD.org_grn AND OLD.bot_grn = ANY (bots);
    RETURN NULL;
END
$$;
CREATE TRIGGER org_skills_bot_left AFTER UPDATE OF bot_grn ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS NOT NULL AND NEW.bot_grn IS DISTINCT FROM OLD.bot_grn)
    EXECUTE FUNCTION org_skills_unseat();
CREATE TRIGGER org_skills_seat_deleted AFTER DELETE ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS NOT NULL)
    EXECUTE FUNCTION org_skills_unseat();

-- A declared bot is gone when its declaration is tombstoned or deleted.
CREATE FUNCTION org_skills_undeclare() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_bot text := 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id;
BEGIN
    UPDATE org_skills SET bots = array_remove(bots, v_bot) WHERE v_bot = ANY (bots);
    RETURN NULL;
END
$$;
CREATE TRIGGER org_skills_bot_undeclared AFTER UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW WHEN (NEW.kind = 'Bot' AND NEW.tombstoned AND NOT OLD.tombstoned)
    EXECUTE FUNCTION org_skills_undeclare();
CREATE TRIGGER org_skills_declaration_deleted AFTER DELETE ON bot_declarations
    FOR EACH ROW WHEN (OLD.kind = 'Bot')
    EXECUTE FUNCTION org_skills_undeclare();
