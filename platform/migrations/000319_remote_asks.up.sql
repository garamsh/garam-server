-- A PC with remote use off is asked to show its approval code (garam
-- ADR-0514). remote_asks holds, of such a PC, that its stream is open,
-- and of any PC when it was asked lately, which bounds how often. No
-- request is kept. An approval begun for a request takes the new
-- device's parts from the asking session alone.
--
-- What this does to stored rows: nothing. The table is new and the
-- column starts empty.
SET LOCAL lock_timeout = '5s';

CREATE TABLE remote_asks (
    owner_grn text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    -- A listed PC's device ID, or the session of a PC with remote use off.
    target text NOT NULL CHECK (octet_length(target) BETWEEN 1 AND 64),
    -- The session that holds the stream, where the target is a session.
    session_id uuid REFERENCES sessions (id) ON DELETE CASCADE,
    -- The newest stream, and when it was last heard of while open.
    stream_id uuid,
    heard_at timestamptz,
    -- When the target was asked within the last hour.
    asked timestamptz[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (owner_grn, target)
);
CREATE INDEX remote_asks_session_idx ON remote_asks (session_id) WHERE session_id IS NOT NULL;

ALTER TABLE remote_approvals ADD COLUMN for_session uuid;
