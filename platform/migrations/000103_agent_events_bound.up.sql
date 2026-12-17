-- The history of an agent's states stays bounded and no longer reads the
-- writer's clock (#2206, ADR-0244).
--
-- Migration 000102 backfilled provisioning_since and runtime_since from
-- updated_at, the time of the last report, which is the latest a state
-- already held can have begun; the comment there names created_at, the
-- time an agent that was never reported began, which the trigger below
-- still uses for a new row.
--
-- The trigger of 000102 stamped a change with NEW.updated_at, so a writer
-- that moved a state without moving updated_at left a since time that
-- was stale. It now stamps the time of the statement, which every writer
-- has. The events of one agent are also kept to the newest 100, the most
-- the API returns, so a bot that flaps does not grow the table.
CREATE OR REPLACE FUNCTION agents_state_since() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    changed boolean := false;
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.provisioning_since := NEW.created_at;
        NEW.runtime_since := NEW.created_at;
        RETURN NEW;
    END IF;
    IF NEW.provisioning_state IS DISTINCT FROM OLD.provisioning_state THEN
        NEW.provisioning_since := now();
        INSERT INTO agent_events (agent_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.provisioning_since, 'provisioning', NEW.provisioning_state, OLD.provisioning_state);
        changed := true;
    ELSE
        NEW.provisioning_since := OLD.provisioning_since;
    END IF;
    IF NEW.runtime_state IS DISTINCT FROM OLD.runtime_state THEN
        NEW.runtime_since := now();
        INSERT INTO agent_events (agent_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.runtime_since, 'runtime', NEW.runtime_state, OLD.runtime_state);
        changed := true;
    ELSE
        NEW.runtime_since := OLD.runtime_since;
    END IF;
    IF changed THEN
        DELETE FROM agent_events
        WHERE agent_grn = NEW.grn
          AND id NOT IN (
              SELECT id FROM agent_events WHERE agent_grn = NEW.grn
              ORDER BY at DESC, id DESC LIMIT 100);
    END IF;
    RETURN NEW;
END;
$$;
