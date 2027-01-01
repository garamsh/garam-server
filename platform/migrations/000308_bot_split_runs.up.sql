-- A run of given work split from another, for a worker and for the
-- lead's turns about it (garam ADR-0505 decision 22):
--
--   bot_runs.split_from: the run whose askers, mark, depth and
--       conversation it took. A run split from another is told to stop
--       where that one is, counts the hour of given work from it, and
--       counts in no limit of starts.
ALTER TABLE bot_runs ADD COLUMN split_from uuid REFERENCES bot_runs (id) ON DELETE SET NULL;

CREATE INDEX bot_runs_split_from ON bot_runs (split_from) WHERE split_from IS NOT NULL;
