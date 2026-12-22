-- Which AI runs a registered bot, as its owner's PC told it (ADR-0393
-- decision 11). It is text to show and no decision reads it. A company
-- or a model the PC did not tell is null. A declared bot's is read
-- from its declaration and kept nowhere.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE registered_bots
    ADD COLUMN engine text CHECK (char_length(engine) BETWEEN 1 AND 64),
    ADD COLUMN company text CHECK (char_length(company) BETWEEN 1 AND 64),
    ADD COLUMN model text CHECK (char_length(model) BETWEEN 1 AND 128),
    ADD COLUMN ai_told_at timestamptz,
    ADD CONSTRAINT registered_bots_ai_told CHECK (
        (engine IS NULL) = (ai_told_at IS NULL)
        AND (engine IS NOT NULL OR (company IS NULL AND model IS NULL)));
