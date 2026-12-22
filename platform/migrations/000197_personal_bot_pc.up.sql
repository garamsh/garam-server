-- The PC a personal bot is of (ADR-0395 decision 18): the ID that PC
-- drew, and the name it signed in with, which is text to show and no
-- decision reads. A record of before has neither until a PC declares a
-- bot of its name.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE personal_bots
    ADD COLUMN pc text CHECK (pc ~ '^[A-Za-z0-9_-]{16,64}$'),
    ADD COLUMN pc_name text CHECK (char_length(pc_name) BETWEEN 1 AND 100),
    ADD CONSTRAINT personal_bots_pc_name_of_pc CHECK (pc_name IS NULL OR pc IS NOT NULL);

-- One PC holds one bot of a name.
CREATE UNIQUE INDEX personal_bots_name_on_pc ON personal_bots (owner_grn, pc, name) WHERE pc IS NOT NULL;
