-- When each reported state of an agent began, and the changes of state
-- themselves, so the console says since when a bot is in its state and
-- lists its recent events (#2206). Both are kept by a trigger on
-- agents, so every writer of a state is covered and a report that
-- repeats the state moves neither.
ALTER TABLE agents
    ADD COLUMN provisioning_since timestamptz,
    ADD COLUMN runtime_since      timestamptz;

-- A state already held began no later than its last report; created_at
-- is the earliest the history can claim for one never reported.
UPDATE agents SET provisioning_since = updated_at, runtime_since = updated_at;

ALTER TABLE agents
    ALTER COLUMN provisioning_since SET NOT NULL,
    ALTER COLUMN runtime_since SET NOT NULL;

CREATE TABLE agent_events (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    agent_grn text NOT NULL REFERENCES agents (grn) ON DELETE CASCADE,
    at        timestamptz NOT NULL,
    kind      text NOT NULL CHECK (kind IN ('provisioning', 'runtime')),
    state     text NOT NULL,
    previous  text NOT NULL
);

CREATE INDEX agent_events_agent_idx ON agent_events (agent_grn, at DESC, id DESC);

CREATE FUNCTION agents_state_since() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.provisioning_since := NEW.created_at;
        NEW.runtime_since := NEW.created_at;
        RETURN NEW;
    END IF;
    IF NEW.provisioning_state IS DISTINCT FROM OLD.provisioning_state THEN
        NEW.provisioning_since := NEW.updated_at;
        INSERT INTO agent_events (agent_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.updated_at, 'provisioning', NEW.provisioning_state, OLD.provisioning_state);
    ELSE
        NEW.provisioning_since := OLD.provisioning_since;
    END IF;
    IF NEW.runtime_state IS DISTINCT FROM OLD.runtime_state THEN
        NEW.runtime_since := NEW.updated_at;
        INSERT INTO agent_events (agent_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.updated_at, 'runtime', NEW.runtime_state, OLD.runtime_state);
    ELSE
        NEW.runtime_since := OLD.runtime_since;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER agents_state_since BEFORE INSERT OR UPDATE ON agents
    FOR EACH ROW EXECUTE FUNCTION agents_state_since();
