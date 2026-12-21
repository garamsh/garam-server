-- The devices' sessions go with the columns that bound them: without a
-- key a refresh token would be spent as a CLI's.
DELETE FROM sessions WHERE cnf_jkt IS NOT NULL;
ALTER TABLE sessions
    DROP CONSTRAINT sessions_last_used_is_device,
    DROP CONSTRAINT sessions_device_name,
    DROP CONSTRAINT sessions_cnf_jkt,
    DROP COLUMN last_used_at,
    DROP COLUMN device_name,
    DROP COLUMN cnf_jkt;
