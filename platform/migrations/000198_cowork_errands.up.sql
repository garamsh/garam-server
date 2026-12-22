-- Errands (garam ADR-0398; garam-server ADR-0395 decisions 9 to 11 and
-- 16): a task its assignee has a personal bot of their own do.
--
-- cowork_errands holds one row for each press. Its page, its bot and
-- its owner are named by text and no foreign key, since the row
-- outlives them: a PC asks of an errand after its task is gone, and
-- what a bot wrote names it after the bot was deleted. A row says no
-- word of the task. cowork_errand_events is its audit, which says none
-- either.
--
-- A page that goes to the trash, a bot that is deleted or switched off
-- and a member who leaves or is suspended end their errands in the
-- transaction that did it, whichever statement that is.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

CREATE TABLE cowork_errands (
    owner_grn text NOT NULL,
    id        uuid NOT NULL,
    org_grn   text NOT NULL,
    node_id   uuid NOT NULL,
    bot_grn   text NOT NULL,
    -- The bot's name when it was picked.
    bot_name  text NOT NULL,
    state     text NOT NULL DEFAULT 'waiting'
        CHECK (state IN ('waiting', 'working', 'asking', 'stopped', 'over')),
    since     timestamptz NOT NULL DEFAULT now(),
    runs      integer NOT NULL DEFAULT 0 CHECK (runs >= 0),
    made_at   timestamptz NOT NULL DEFAULT now(),
    over_why  text CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left')),
    PRIMARY KEY (owner_grn, id),
    CONSTRAINT cowork_errands_over CHECK ((state = 'over') = (over_why IS NOT NULL))
);

CREATE UNIQUE INDEX cowork_errands_live ON cowork_errands (node_id) WHERE state <> 'over';
CREATE INDEX cowork_errands_live_owner ON cowork_errands (owner_grn, org_grn) WHERE state <> 'over';
CREATE INDEX cowork_errands_live_bot ON cowork_errands (bot_grn) WHERE state <> 'over';

CREATE TABLE cowork_errand_events (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn   text NOT NULL,
    owner_grn text NOT NULL,
    errand_id uuid NOT NULL,
    node_id   uuid NOT NULL,
    bot_grn   text NOT NULL,
    -- The state the errand came to, and why where that is over.
    state     text NOT NULL,
    why       text,
    at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX cowork_errand_events_errand ON cowork_errand_events (owner_grn, errand_id, id);

CREATE FUNCTION cowork_errand_recorded() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO cowork_errand_events (org_grn, owner_grn, errand_id, node_id, bot_grn, state, why)
    VALUES (NEW.org_grn, NEW.owner_grn, NEW.id, NEW.node_id, NEW.bot_grn, NEW.state, NEW.over_why);
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errand_made
    AFTER INSERT ON cowork_errands
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_recorded();
CREATE TRIGGER cowork_errand_changed
    AFTER UPDATE OF state ON cowork_errands
    FOR EACH ROW WHEN (OLD.state <> NEW.state) EXECUTE FUNCTION cowork_errand_recorded();

CREATE FUNCTION cowork_errands_of_page_end() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands SET state = 'over', since = now(), over_why = 'page_gone'
    WHERE node_id = OLD.id AND state <> 'over';
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_end_with_trash
    AFTER UPDATE OF trashed_at ON cowork_nodes
    FOR EACH ROW WHEN (OLD.trashed_at IS NULL AND NEW.trashed_at IS NOT NULL)
    EXECUTE FUNCTION cowork_errands_of_page_end();
CREATE TRIGGER cowork_errands_end_with_page
    AFTER DELETE ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_of_page_end();

CREATE FUNCTION cowork_errands_of_bot_end() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands
    SET state = 'over', since = now(), over_why = CASE TG_OP WHEN 'DELETE' THEN 'bot_gone' ELSE 'bot_off' END
    WHERE bot_grn = OLD.grn AND state <> 'over';
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_end_with_switch
    AFTER UPDATE OF switched_off_at ON personal_bots
    FOR EACH ROW WHEN (OLD.switched_off_at IS NULL AND NEW.switched_off_at IS NOT NULL)
    EXECUTE FUNCTION cowork_errands_of_bot_end();
CREATE TRIGGER cowork_errands_end_with_bot
    AFTER DELETE ON personal_bots
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_of_bot_end();

CREATE FUNCTION cowork_errands_of_member_end() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    UPDATE cowork_errands SET state = 'over', since = now(), over_why = 'left'
    WHERE owner_grn = OLD.user_grn AND org_grn = OLD.org_grn AND state <> 'over';
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errands_end_with_suspension
    AFTER UPDATE OF suspended_at ON org_members
    FOR EACH ROW WHEN (OLD.suspended_at IS NULL AND NEW.suspended_at IS NOT NULL)
    EXECUTE FUNCTION cowork_errands_of_member_end();
CREATE TRIGGER cowork_errands_end_with_member
    AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION cowork_errands_of_member_end();

-- Last, so that the lock on orgs, which stops its readers, is held for
-- no wait on another table.
ALTER TABLE orgs ADD COLUMN errands boolean NOT NULL DEFAULT true;
