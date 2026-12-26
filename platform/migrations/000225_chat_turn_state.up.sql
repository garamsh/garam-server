-- What the request a bot's process holds for the turn it runs is told
-- (ADR-0418 decisions 4, 7 and 8).
SET LOCAL lock_timeout = '5s';

ALTER TABLE bot_chat_turns
    -- When the person stopped the turn.
    ADD COLUMN stopped_at    timestamptz,
    -- Until when the person of the conversation counts as looking at the
    -- turn's work, which a stream of it moves on.
    ADD COLUMN watched_until timestamptz;

-- A turn that was handed out and then deleted, with its chat or with
-- whoever wrote it. A process still working on it is told so, where
-- "not found" would read as a garam of before.
CREATE TABLE bot_chat_gone_turns (
    turn_id uuid PRIMARY KEY,
    bot_grn text NOT NULL,
    gone_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX bot_chat_gone_turns_at_idx ON bot_chat_gone_turns (gone_at);

-- Every way a turn goes is a delete of its row, a cascade among them,
-- and whichever writes what a held request waits for, the announcement
-- leaves with the same commit.
CREATE FUNCTION bot_chat_turn_announce() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.claim_id IS NOT NULL THEN
            INSERT INTO bot_chat_gone_turns (turn_id, bot_grn) VALUES (OLD.id, OLD.bot_grn)
            ON CONFLICT (turn_id) DO NOTHING;
            PERFORM pg_notify('garam_chat_turn', OLD.id::text);
        END IF;
        RETURN NULL;
    END IF;
    IF NEW.stopped_at IS DISTINCT FROM OLD.stopped_at
        OR (NEW.watched_until > now() AND (OLD.watched_until IS NULL OR OLD.watched_until <= now())) THEN
        PERFORM pg_notify('garam_chat_turn', NEW.id::text);
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_chat_turns_announce_gone
    AFTER DELETE ON bot_chat_turns
    FOR EACH ROW EXECUTE FUNCTION bot_chat_turn_announce();

CREATE TRIGGER bot_chat_turns_announce_change
    AFTER UPDATE OF stopped_at, watched_until ON bot_chat_turns
    FOR EACH ROW EXECUTE FUNCTION bot_chat_turn_announce();

-- A turn that is over takes no further report, so the rows that only
-- kept a dropped step from being counted again go (ADR-0418).
CREATE FUNCTION bot_chat_turn_forget_dropped() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM bot_chat_steps WHERE turn_id = NEW.id AND dropped;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_chat_turns_forget_dropped
    AFTER UPDATE OF completed_at ON bot_chat_turns
    FOR EACH ROW WHEN (OLD.completed_at IS NULL AND NEW.completed_at IS NOT NULL)
    EXECUTE FUNCTION bot_chat_turn_forget_dropped();
