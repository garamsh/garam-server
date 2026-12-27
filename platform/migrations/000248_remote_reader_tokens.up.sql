-- The token a phone's notification extension reads with (ADR-0447): its
-- hash alone, one for a phone, and how often it was read with lately.
-- An envelope notes when it came with an ask to wake its recipient,
-- which is what the token reads.
--
-- What this does to stored rows: nothing. The table is new, and the
-- column added is null in every envelope that waits, so none of those
-- is read with a token.
SET LOCAL lock_timeout = '5s';

-- The head of a list first, as a write takes them.
LOCK TABLE remote_lists, remote_envelopes, remote_devices IN SHARE ROW EXCLUSIVE MODE;

ALTER TABLE remote_envelopes ADD COLUMN woken_at timestamptz;

CREATE TABLE remote_reader_tokens (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    window_at timestamptz,
    reads integer NOT NULL DEFAULT 0,
    PRIMARY KEY (owner_grn, device_id),
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);

-- A reader token goes with its phone's place in the list and with the
-- session it was opened from, also where another takes that one's place
-- at once.
CREATE FUNCTION remote_forget_reader() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM remote_reader_tokens WHERE owner_grn = NEW.owner_grn AND device_id = NEW.device_id;
    RETURN NULL;
END $$;

CREATE TRIGGER remote_devices_forget_reader AFTER UPDATE OF removed_sequence, session_id ON remote_devices
    FOR EACH ROW WHEN (NEW.removed_sequence IS NOT NULL
        OR (OLD.session_id IS NOT NULL AND NEW.session_id IS DISTINCT FROM OLD.session_id))
    EXECUTE FUNCTION remote_forget_reader();
