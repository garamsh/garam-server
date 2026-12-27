-- What a device's stream is served from (ADR-0447): which stream of a
-- device is the one, the last kept number garam was given of each
-- sender, and the announcement that wakes the streams of every process.
--
-- What this does to stored rows: nothing. The tables are new and the
-- tables the triggers are on keep their rows as they are.
SET LOCAL lock_timeout = '5s';

-- In the order a write takes them, the head of a list first, and a
-- sign-out the three after it.
LOCK TABLE remote_lists, remote_leavings, remote_envelopes, remote_devices, remote_key_documents
    IN SHARE ROW EXCLUSIVE MODE;

-- The newest stream a device opened. A device is connected while it is
-- open and was heard of lately.
CREATE TABLE remote_streams (
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    stream_id uuid NOT NULL,
    open boolean NOT NULL,
    heard_at timestamptz NOT NULL,
    PRIMARY KEY (owner_grn, device_id),
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);

-- Kept past the envelope, so that a recipient learns of one that is
-- gone.
CREATE TABLE remote_kept_numbers (
    owner_grn text NOT NULL,
    recipient_id bytea NOT NULL,
    sender_id bytea NOT NULL,
    number bigint NOT NULL CHECK (number >= 1),
    PRIMARY KEY (owner_grn, recipient_id, sender_id),
    FOREIGN KEY (owner_grn, recipient_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE,
    FOREIGN KEY (owner_grn, sender_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);

CREATE FUNCTION remote_note_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO remote_kept_numbers (owner_grn, recipient_id, sender_id, number)
    VALUES (NEW.owner_grn, NEW.recipient_id, NEW.sender_id, NEW.number)
    ON CONFLICT (owner_grn, recipient_id, sender_id)
    DO UPDATE SET number = greatest(remote_kept_numbers.number, EXCLUDED.number);
    RETURN NULL;
END $$;

CREATE TRIGGER remote_envelopes_note_kept AFTER INSERT ON remote_envelopes
    FOR EACH ROW WHEN (NEW.class = 'kept') EXECUTE FUNCTION remote_note_kept();

-- The payload is the person's GRN and nothing else: a stream reads what
-- changed itself.
CREATE FUNCTION remote_announce() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('garam_remote', NEW.owner_grn);
    RETURN NULL;
END $$;

CREATE TRIGGER remote_lists_announce AFTER INSERT OR UPDATE ON remote_lists
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
CREATE TRIGGER remote_devices_announce AFTER UPDATE OF session_id, removed_sequence ON remote_devices
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
CREATE TRIGGER remote_key_documents_announce AFTER INSERT OR UPDATE ON remote_key_documents
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
CREATE TRIGGER remote_envelopes_announce AFTER INSERT OR UPDATE ON remote_envelopes
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
CREATE TRIGGER remote_leavings_announce AFTER INSERT OR UPDATE ON remote_leavings
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
-- A beat changes heard_at alone and wakes no one.
CREATE TRIGGER remote_streams_announce AFTER INSERT OR UPDATE OF stream_id, open ON remote_streams
    FOR EACH ROW EXECUTE FUNCTION remote_announce();
