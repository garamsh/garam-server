-- The versions of skills the owner of a seat's bot accepted for it
-- (ADR-0429 decision 8). An acceptance is of one bot in its seat.
--
-- What this does to stored rows: nothing. Every bot in a seat begins
-- with none.
SET LOCAL lock_timeout = '5s';

CREATE TABLE org_skill_acceptances (
    bot_grn     text NOT NULL,
    page_id     uuid NOT NULL,
    version     integer NOT NULL,
    accepted_by text NOT NULL,
    accepted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (bot_grn, page_id, version),
    FOREIGN KEY (page_id, version) REFERENCES org_skill_versions (page_id, version) ON DELETE CASCADE
);
CREATE INDEX org_skill_acceptances_version ON org_skill_acceptances (page_id, version);
CREATE INDEX org_skill_acceptances_by ON org_skill_acceptances (accepted_by);

-- They go as the bot leaves its seat, however it does: its registration
-- ending empties the seat, and so does taking it out.
CREATE FUNCTION org_skill_acceptances_end() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM org_skill_acceptances WHERE bot_grn = OLD.bot_grn;
    RETURN NULL;
END
$$;
CREATE TRIGGER org_skill_acceptances_left AFTER UPDATE OF bot_grn ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS NOT NULL AND NEW.bot_grn IS DISTINCT FROM OLD.bot_grn)
    EXECUTE FUNCTION org_skill_acceptances_end();
CREATE TRIGGER org_skill_acceptances_seat_deleted AFTER DELETE ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS NOT NULL)
    EXECUTE FUNCTION org_skill_acceptances_end();
