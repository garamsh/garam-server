SET LOCAL lock_timeout = '5s';

ALTER TABLE personal_bots
    DROP COLUMN ai_model,
    DROP COLUMN ai_engine;
