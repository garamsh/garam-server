SET LOCAL lock_timeout = '5s';

ALTER TABLE registered_bots
    DROP CONSTRAINT registered_bots_ai_told,
    DROP COLUMN engine,
    DROP COLUMN company,
    DROP COLUMN model,
    DROP COLUMN ai_told_at;
