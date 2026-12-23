-- The errand a personal bot was on when what it did told somebody
-- (ADR-0395 decision 19), as a comment, a change and a task's move hold
-- it: its row is where the bot's name and look are read from, and stays
-- when the bot is deleted. Null for a notice of anybody else, and of a
-- bot's from before.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_notices ADD COLUMN errand_id uuid;
