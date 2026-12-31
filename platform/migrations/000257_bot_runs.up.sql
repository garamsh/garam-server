-- The runs of the bots of organizations (garam ADR-0481; ADR-0475
-- decisions 1 to 3). A run is one piece of work a bot is at. Its ID
-- stands in the bot's token, and every request with the token reads the
-- row again.
--
-- What this adds:
--   bot_runs: one row a run, with no word of anybody's.
--   bot_run_askers: who asked for a run, which only grows.
--   bot_run_places: the instances and the desktop sessions that say
--       which run a token is for, and the registered bots whose owner
--       began a run of theirs, and since when.
--
--   the connector's record: the route by which an instance asks
--       whether a run stands.
--
-- What this does to stored rows: that record names one route more.
-- A chat turn handed out before this has no run.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn      text NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('chat', 'given', 'automation', 'wait', 'owner')),
    -- Where the bot runs: the instance that hosts it, or the session of
    -- the desktop that does. A run whose place went has neither, and
    -- stands nowhere.
    instance_grn text REFERENCES instances (grn) ON DELETE SET NULL,
    session_id   uuid REFERENCES sessions (id) ON DELETE SET NULL,
    -- The ID a desktop drew for its request, so that the request sent
    -- again makes no second run.
    request_id   uuid,
    -- The run that was cut off and that this one goes on in place of.
    -- One run alone does, and the row outlives that run's.
    after_id     uuid UNIQUE,
    -- The chat turn the run was handed out with. It is no foreign key:
    -- a turn goes with its chat, and the run is ended and kept.
    turn_id      uuid,
    -- Whether words from outside the organization are in the run.
    outside      boolean NOT NULL DEFAULT false,
    begun_at     timestamptz NOT NULL DEFAULT now(),
    -- When a desktop last said that the run goes on.
    renewed_at   timestamptz,
    stop_at      timestamptz,
    ended_at     timestamptz,
    ended        text CHECK (ended IN ('done', 'failed', 'stopped', 'cut_off', 'not_begun', 'not_chosen')),
    CONSTRAINT bot_runs_place_check CHECK (num_nonnulls(instance_grn, session_id) <= 1),
    CONSTRAINT bot_runs_end_said_check CHECK ((ended_at IS NULL) = (ended IS NULL))
);
CREATE UNIQUE INDEX bot_runs_request ON bot_runs (session_id, bot_grn, request_id) WHERE request_id IS NOT NULL;
CREATE INDEX bot_runs_of_turn ON bot_runs (turn_id) WHERE turn_id IS NOT NULL;
CREATE INDEX bot_runs_of_bot ON bot_runs (bot_grn, begun_at DESC);
CREATE INDEX bot_runs_of_org ON bot_runs (org_grn);
CREATE INDEX bot_runs_of_instance ON bot_runs (instance_grn) WHERE instance_grn IS NOT NULL;
CREATE INDEX bot_runs_of_session ON bot_runs (session_id) WHERE session_id IS NOT NULL;
CREATE INDEX bot_runs_open ON bot_runs (begun_at) WHERE ended_at IS NULL;
CREATE INDEX bot_runs_over ON bot_runs (ended_at) WHERE ended_at IS NOT NULL;

CREATE TABLE bot_run_askers (
    run_id  uuid NOT NULL REFERENCES bot_runs (id) ON DELETE CASCADE,
    who_grn text NOT NULL,
    PRIMARY KEY (run_id, who_grn)
);

CREATE TABLE bot_run_places (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    instance_grn text UNIQUE REFERENCES instances (grn) ON DELETE CASCADE,
    session_id   uuid UNIQUE REFERENCES sessions (id) ON DELETE CASCADE,
    bot_grn      text UNIQUE REFERENCES registered_bots (grn) ON DELETE CASCADE,
    since        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT bot_run_places_one_check CHECK (num_nonnulls(instance_grn, session_id, bot_grn) = 1)
);

-- The mark of outside words only rises, and a run that ended stays so.
-- Whatever writes the row is held to both.
CREATE FUNCTION bot_runs_only_forward() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.outside AND NOT NEW.outside THEN
        RAISE EXCEPTION 'the mark of outside words of a run is not taken back';
    END IF;
    IF OLD.ended_at IS NOT NULL AND (NEW.ended_at, NEW.ended) IS DISTINCT FROM (OLD.ended_at, OLD.ended) THEN
        RAISE EXCEPTION 'a run that ended is not begun again';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER bot_runs_only_forward BEFORE UPDATE ON bot_runs
    FOR EACH ROW EXECUTE FUNCTION bot_runs_only_forward();

-- Every way a turn ends completes its row, every way it goes deletes
-- it, and every stop is written on it. So its run is ended or told to
-- stop in the same commit, whichever it was.
CREATE FUNCTION bot_run_follows_turn() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE bot_runs SET ended_at = now(), ended = 'stopped' WHERE turn_id = OLD.id AND ended_at IS NULL;
    ELSIF NEW.completed_at IS NOT NULL THEN
        UPDATE bot_runs SET ended_at = now(), ended = CASE WHEN NEW.stopped_at IS NULL THEN 'done' ELSE 'stopped' END
        WHERE turn_id = NEW.id AND ended_at IS NULL;
    ELSE
        UPDATE bot_runs SET stop_at = coalesce(stop_at, NEW.stopped_at) WHERE turn_id = NEW.id AND ended_at IS NULL;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_run_goes_with_turn
    AFTER DELETE ON bot_chat_turns
    FOR EACH ROW EXECUTE FUNCTION bot_run_follows_turn();
CREATE TRIGGER bot_run_ends_with_turn
    AFTER UPDATE OF completed_at, stopped_at ON bot_chat_turns
    FOR EACH ROW WHEN (OLD.completed_at IS DISTINCT FROM NEW.completed_at OR OLD.stopped_at IS DISTINCT FROM NEW.stopped_at)
    EXECUTE FUNCTION bot_run_follows_turn();

UPDATE apps
SET machine_operations = array_append(machine_operations, 'GET /bots/{bot}/runs/{run}')
WHERE slug = 'garam-bot-connector'
  AND NOT ('GET /bots/{bot}/runs/{run}' = ANY (machine_operations));
