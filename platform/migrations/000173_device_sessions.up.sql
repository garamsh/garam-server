-- A native client's session is a device: bound to the key its code
-- redemption proved (DPoP, RFC 9449), named by what the client said it
-- runs on, and lapsing after 90 days unused (ADR-0362 decision 8,
-- ADR-0369).
--
-- cnf_jkt is the RFC 7638 thumbprint of that key, which every refresh
-- must prove again; a session without one is the CLI's, which the
-- device grant refreshes as before. last_used_at is when the device
-- last redeemed or refreshed, and the lapse counts from it.
ALTER TABLE sessions
    ADD COLUMN cnf_jkt      text,
    ADD COLUMN device_name  text,
    ADD COLUMN last_used_at timestamptz,
    ADD CONSTRAINT sessions_cnf_jkt CHECK (cnf_jkt IS NULL OR (kind = 'cli' AND char_length(cnf_jkt) = 43)),
    ADD CONSTRAINT sessions_device_name CHECK (
        device_name IS NULL OR (cnf_jkt IS NOT NULL AND char_length(device_name) BETWEEN 1 AND 100)),
    ADD CONSTRAINT sessions_last_used_is_device CHECK ((cnf_jkt IS NULL) = (last_used_at IS NULL));
