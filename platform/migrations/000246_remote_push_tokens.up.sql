-- Where a phone is woken (ADR-0450): its one push token, and how often
-- garam asked the push service of it.
--
-- What this does to stored rows: nothing. The table is new and the tables
-- the triggers are on keep their rows as they are.
SET LOCAL lock_timeout = '5s';

-- In the order a write takes them, the head of a list first, and a
-- sign-out the two after it.
LOCK TABLE remote_lists, remote_leavings, remote_devices IN SHARE ROW EXCLUSIVE MODE;

CREATE TABLE remote_push_tokens (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    platform text NOT NULL CHECK (platform IN ('ios', 'android')),
    token text NOT NULL CHECK (octet_length(token) BETWEEN 1 AND 4096),
    language text NOT NULL CHECK (language IN ('ko', 'en')),
    -- New with every registration, so that what a push service says of
    -- one leaves a later one.
    registration uuid NOT NULL,
    asked_at timestamptz,
    day date,
    asked_that_day integer NOT NULL DEFAULT 0,
    PRIMARY KEY (owner_grn, device_id),
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);

-- A token goes with what made it the device's: its place in the list and
-- its session.
CREATE FUNCTION remote_forget_push() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM remote_push_tokens WHERE owner_grn = NEW.owner_grn AND device_id = NEW.device_id;
    RETURN NULL;
END $$;

CREATE TRIGGER remote_devices_forget_push AFTER UPDATE OF removed_sequence, session_id ON remote_devices
    FOR EACH ROW WHEN (NEW.removed_sequence IS NOT NULL OR (OLD.session_id IS NOT NULL AND NEW.session_id IS NULL))
    EXECUTE FUNCTION remote_forget_push();
CREATE TRIGGER remote_leavings_forget_push AFTER INSERT OR UPDATE ON remote_leavings
    FOR EACH ROW WHEN (NEW.released_at IS NOT NULL)
    EXECUTE FUNCTION remote_forget_push();
