-- What this does to stored rows: sessions gets a column that is NULL in
-- every row there is, which reads as a sign-in of unknown time. The other
-- table is new.
SET LOCAL lock_timeout = '5s';

-- When a device's session was signed in. Its created_at is when the
-- device redeemed the code, which an older sign-in can have issued.
ALTER TABLE sessions ADD COLUMN authenticated_at timestamptz;

-- Every session that claimed a device and still has its row. A session
-- claims one device, and a removal ends each that claimed the removed one.
CREATE TABLE remote_claims (
    session_id uuid PRIMARY KEY REFERENCES sessions (id) ON DELETE CASCADE,
    owner_grn text NOT NULL,
    device_id bytea NOT NULL,
    FOREIGN KEY (owner_grn, device_id) REFERENCES remote_devices (owner_grn, device_id) ON DELETE CASCADE
);
CREATE INDEX remote_claims_device_idx ON remote_claims (owner_grn, device_id);

-- A session that is signed out ends what its device had at once
-- (ADR-0447): a browser's leaving is released and what waits for a
-- browser, and what it sent, is deleted. Every way a session is ended
-- goes through here. One that had lapsed already is only forgotten.
CREATE FUNCTION remote_devices_signed_out() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE remote_leavings l SET released_at = now() FROM remote_devices d
    WHERE d.session_id = OLD.id AND d.removed_sequence IS NULL
        AND l.owner_grn = d.owner_grn AND l.device_id = d.device_id AND l.released_at IS NULL;
    -- Locked in the order of the key, which is the order a device takes
    -- them in.
    DELETE FROM remote_envelopes
    WHERE (owner_grn, recipient_id, sender_id, class, number) IN (
        SELECT e.owner_grn, e.recipient_id, e.sender_id, e.class, e.number FROM remote_envelopes e
        JOIN remote_devices d
            ON d.owner_grn = e.owner_grn AND (d.device_id = e.recipient_id OR d.device_id = e.sender_id)
        WHERE d.session_id = OLD.id AND d.kind = 'browser'
        ORDER BY e.recipient_id, e.sender_id, e.class, e.number
        FOR UPDATE OF e);
    RETURN OLD;
END $$;

CREATE TRIGGER sessions_sign_out_remote_devices BEFORE DELETE ON sessions
    FOR EACH ROW WHEN (OLD.expires_at > now() OR OLD.refresh_expires_at > now())
    EXECUTE FUNCTION remote_devices_signed_out();
