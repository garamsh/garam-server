-- The name people read for a personal bot (garam ADR-0401): its owner's
-- words, shown in place of `name`, and no decision reads it.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE personal_bots
    ADD COLUMN display_name text CHECK (char_length(display_name) BETWEEN 1 AND 100);
