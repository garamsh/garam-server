CREATE OR REPLACE FUNCTION agents_state_since() RETURNS trigger LANGUAGE plpgsql AS $$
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
