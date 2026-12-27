SET LOCAL lock_timeout = '5s';

-- A build without the kind would read one as a browser's, so they end.
DELETE FROM sessions WHERE kind = 'chat';

ALTER TABLE sessions DROP CONSTRAINT sessions_kind,
    ADD CONSTRAINT sessions_kind CHECK (kind IN ('browser', 'cli'));

ALTER TABLE sessions DROP CONSTRAINT sessions_signed_in_from_is_browser,
    ADD CONSTRAINT sessions_signed_in_from_is_browser CHECK (
        signed_in_from IS NULL OR kind = 'browser');
