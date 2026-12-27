SET LOCAL lock_timeout = '5s';

ALTER TABLE sessions
    DROP COLUMN previous_refresh_hash,
    DROP COLUMN previous_refresh_until;
