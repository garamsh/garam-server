-- The engine and model a personal bot's PC says it runs on (garam
-- ADR-0416): null where it said none. No decision reads either.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE personal_bots
    ADD COLUMN ai_engine text,
    ADD COLUMN ai_model text CHECK (ai_model IS NULL OR ai_engine IS NOT NULL);
