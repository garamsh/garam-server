-- A run of given work split from another, for a worker and for the
-- lead's turns about it (garam ADR-0505 decision 22):
--
--   bot_runs.split_from: the run whose askers, mark, depth and
--       conversation it took. A run split from another is told to stop
--       where that one is, counts the hour of given work from it, and
--       counts in no limit of starts.
--
-- A lock that is not had in 5 seconds is given up, and asked for again,
-- 12 times in all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE bot_runs IN ACCESS EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

ALTER TABLE bot_runs ADD COLUMN split_from uuid REFERENCES bot_runs (id) ON DELETE SET NULL;

CREATE INDEX bot_runs_split_from ON bot_runs (split_from) WHERE split_from IS NOT NULL;

-- The ended runs of a task that a write of it still reaches, as another
-- may be split from them.
CREATE INDEX bot_runs_split_source_of_task ON bot_runs (org_grn, task_id)
    WHERE kind = 'given' AND split_from IS NULL AND stop_at IS NULL AND session_id IS NOT NULL
        AND ended IN ('done', 'failed', 'stopped');
