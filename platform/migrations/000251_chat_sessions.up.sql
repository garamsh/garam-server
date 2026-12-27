-- A session of the chat with a PC's bots is a third kind (ADR-0460),
-- which only the routes of a person's devices and two others read.
--
-- What this does to stored rows: nothing. The kinds they have are still
-- allowed.
SET LOCAL lock_timeout = '5s';

ALTER TABLE sessions DROP CONSTRAINT sessions_kind,
    ADD CONSTRAINT sessions_kind CHECK (kind IN ('browser', 'cli', 'chat'));

-- It is opened from a sign-in, as a web client's session is.
ALTER TABLE sessions DROP CONSTRAINT sessions_signed_in_from_is_browser,
    ADD CONSTRAINT sessions_signed_in_from_is_browser CHECK (
        signed_in_from IS NULL OR kind IN ('browser', 'chat'));
