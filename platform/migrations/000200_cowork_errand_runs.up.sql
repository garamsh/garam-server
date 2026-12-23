-- The runs of an errand (garam ADR-0398 decision 14; garam-server
-- ADR-0395 decisions 12, 16 and 17). A run is held by the session of
-- the PC that took it and by a key the PC keeps in memory, and goes on
-- for as long as garam hears that key.
--
-- An errand its PC does not hold, one that waits, has none of the
-- three. session_id has no foreign key, since a row outlives the
-- session, and the session's end is what ends the errand.
SET LOCAL lock_timeout = '5s';

-- The triggers on the tables everybody writes come first, in the order
-- the server locks those tables, so that the errands are not held while
-- this waits for one of them. A function's columns are read when it
-- runs.
CREATE FUNCTION cowork_errands_of_session_end() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands SET state = 'over', since = now(), over_why = 'device_gone'
    WHERE session_id = OLD.id AND state <> 'over';
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_end_with_session
    AFTER DELETE ON sessions
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_of_session_end();

CREATE FUNCTION cowork_errands_owner_left() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands SET left_at = now() WHERE owner_grn = OLD.user_grn AND org_grn = OLD.org_grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_left_with_member
    AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_owner_left();

CREATE FUNCTION cowork_errands_page_gone() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands SET gone_at = coalesce(OLD.trashed_at, now()) WHERE node_id = OLD.id;
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_gone_with_page
    AFTER DELETE ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_page_gone();

ALTER TABLE cowork_errands
    ADD COLUMN session_id   uuid,
    ADD COLUMN run_key      text CHECK (run_key ~ '^[A-Za-z0-9_-]{43}$'),
    ADD COLUMN heard_at     timestamptz,
    -- The conversation of the task and the bot the last run was in, and
    -- whether that run began it.
    ADD COLUMN conversation integer CHECK (conversation > 0),
    ADD COLUMN fresh        boolean NOT NULL DEFAULT false,
    -- Why the last run that stopped did. One that is stopped by the
    -- clock and was not written yet has none.
    ADD COLUMN stopped_why  text CHECK (stopped_why IN ('failed', 'cut_off', 'unheard', 'waited')),
    -- Since when the page is deleted for good, or the owner is out of
    -- the organization: what a PC counts the days of its copy from.
    ADD COLUMN gone_at      timestamptz,
    ADD COLUMN left_at      timestamptz,
    DROP CONSTRAINT cowork_errands_over_why_check,
    ADD CONSTRAINT cowork_errands_over_why_check CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left', 'device_gone', 'unreadable')),
    ADD CONSTRAINT cowork_errands_run CHECK (state <> 'working'
        OR runs > 0 AND session_id IS NOT NULL AND run_key IS NOT NULL AND heard_at IS NOT NULL AND conversation IS NOT NULL);

CREATE INDEX cowork_errands_node ON cowork_errands (node_id, bot_grn);
CREATE INDEX cowork_errands_live_session ON cowork_errands (session_id) WHERE state <> 'over' AND session_id IS NOT NULL;

ALTER TABLE cowork_errand_events
    ADD COLUMN run        integer,
    ADD COLUMN session_id uuid;

CREATE OR REPLACE FUNCTION cowork_errand_recorded() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO cowork_errand_events (org_grn, owner_grn, errand_id, node_id, bot_grn, state, why, run, session_id)
    VALUES (NEW.org_grn, NEW.owner_grn, NEW.id, NEW.node_id, NEW.bot_grn, NEW.state,
        CASE NEW.state WHEN 'stopped' THEN NEW.stopped_why ELSE NEW.over_why END, NEW.runs, NEW.session_id);
    RETURN NULL;
END
$$;
