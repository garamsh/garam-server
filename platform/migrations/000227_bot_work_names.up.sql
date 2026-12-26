-- The names the bots of a PC gave their works, kept for their owner
-- alone (ADR-0418 decision 11). The rows carry no organization.
SET LOCAL lock_timeout = '5s';

-- A PC is its session, so signing it out takes all it sent.
CREATE TABLE bot_work_pcs (
    session_id uuid PRIMARY KEY REFERENCES sessions (id) ON DELETE CASCADE,
    owner_grn  text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    revision   bigint NOT NULL,
    heard_at   timestamptz NOT NULL
);

CREATE INDEX bot_work_pcs_heard_idx ON bot_work_pcs (heard_at);
CREATE INDEX bot_work_pcs_owner_idx ON bot_work_pcs (owner_grn);

CREATE TABLE bot_work_names (
    row_id         uuid PRIMARY KEY,
    session_id     uuid NOT NULL REFERENCES bot_work_pcs (session_id) ON DELETE CASCADE,
    entry_id       text NOT NULL,
    owner_grn      text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    bot_grn        text NOT NULL,
    state          text NOT NULL CHECK (state IN ('running', 'done', 'failed', 'stopped')),
    started_at     timestamptz NOT NULL,
    ended_at       timestamptz,
    -- When garam first took the end, which the hour a row is kept for
    -- is counted from.
    ended_taken_at timestamptz,
    key_version    integer NOT NULL CHECK (key_version > 0),
    name_sealed    bytea NOT NULL,
    UNIQUE (session_id, entry_id),
    CHECK ((state = 'running') = (ended_at IS NULL)),
    CHECK ((ended_at IS NULL) = (ended_taken_at IS NULL))
);

CREATE INDEX bot_work_names_owner_idx ON bot_work_names (owner_grn);
CREATE INDEX bot_work_names_bot_idx ON bot_work_names (bot_grn);
CREATE INDEX bot_work_names_ended_idx ON bot_work_names (ended_taken_at);

-- A bot that is gone, or is another's, takes its names with it in the
-- same transaction, whichever statement does it.
CREATE FUNCTION bot_work_names_forget() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM bot_work_names WHERE bot_grn = OLD.grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER personal_bots_forget_work_names
    AFTER DELETE ON personal_bots
    FOR EACH ROW EXECUTE FUNCTION bot_work_names_forget();

CREATE TRIGGER personal_bots_forget_work_names_of_owner
    AFTER UPDATE OF owner_grn ON personal_bots
    FOR EACH ROW WHEN (NEW.owner_grn IS DISTINCT FROM OLD.owner_grn)
    EXECUTE FUNCTION bot_work_names_forget();

CREATE TRIGGER registered_bots_forget_work_names
    AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_work_names_forget();

CREATE TRIGGER registered_bots_forget_work_names_of_owner
    AFTER UPDATE OF owner_grn, state ON registered_bots
    FOR EACH ROW WHEN (NEW.owner_grn IS DISTINCT FROM OLD.owner_grn OR NEW.state = 'ended')
    EXECUTE FUNCTION bot_work_names_forget();
