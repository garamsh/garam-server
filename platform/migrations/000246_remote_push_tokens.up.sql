-- Where a phone is woken (ADR-0450): its one push token, and how often
-- garam asked the push service of it. A row without a token holds the
-- counts alone.
--
-- What this does to stored rows: nothing. The table is new and the table
-- the trigger is on keeps its rows as they are.
SET LOCAL lock_timeout = '5s';

CREATE TABLE remote_push_tokens (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    platform text NOT NULL CHECK (platform IN ('ios', 'android')),
    token text CHECK (octet_length(token) BETWEEN 1 AND 4096),
    -- What one token is found by, too long to be indexed itself.
    token_hash bytea CHECK ((token IS NULL) = (token_hash IS NULL)),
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

CREATE UNIQUE INDEX remote_push_tokens_token_key ON remote_push_tokens (platform, token_hash);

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
