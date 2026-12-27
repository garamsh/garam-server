-- The refresh token a device session held before its last refresh, and
-- until when it is still taken once: a device whose answer was lost
-- holds no other.
--
-- What this does to stored rows: nothing. The columns are new and empty.
SET LOCAL lock_timeout = '5s';

ALTER TABLE sessions
    ADD COLUMN previous_refresh_hash text,
    ADD COLUMN previous_refresh_until timestamptz,
    ADD CONSTRAINT sessions_previous_refresh_pair CHECK (
        (previous_refresh_hash IS NULL) = (previous_refresh_until IS NULL));

CREATE INDEX sessions_previous_refresh_idx ON sessions (previous_refresh_hash)
    WHERE previous_refresh_hash IS NOT NULL;
