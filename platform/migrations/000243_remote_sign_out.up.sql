-- A session that is signed out ends what its device had at once
-- (ADR-0447): a browser's leaving is released and what waits for a
-- browser, and what it sent, is deleted. Every way a session is ended
-- goes through here. One that had lapsed already is only forgotten.
CREATE FUNCTION remote_devices_signed_out() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE remote_leavings l SET released_at = now() FROM remote_devices d
    WHERE d.session_id = OLD.id AND d.removed_sequence IS NULL
        AND l.owner_grn = d.owner_grn AND l.device_id = d.device_id AND l.released_at IS NULL;
    DELETE FROM remote_envelopes e USING remote_devices d
    WHERE d.session_id = OLD.id AND d.kind = 'browser'
        AND e.owner_grn = d.owner_grn AND (e.recipient_id = d.device_id OR e.sender_id = d.device_id);
    RETURN OLD;
END $$;

CREATE TRIGGER sessions_sign_out_remote_devices BEFORE DELETE ON sessions
    FOR EACH ROW WHEN (OLD.expires_at > now() OR OLD.refresh_expires_at > now())
    EXECUTE FUNCTION remote_devices_signed_out();
