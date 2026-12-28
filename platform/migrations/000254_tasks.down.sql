SET LOCAL lock_timeout = '5s';

-- A build without these tables has no tasks of the base, so this applies
-- only while there is none. The table is held from before the count, so
-- that no task is made once they were counted.
LOCK TABLE tasks IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM tasks;
    IF n > 0 THEN
        RAISE EXCEPTION '% tasks are kept here and would be lost going back', n;
    END IF;
END
$$;

DROP TABLE task_moving, task_changes, task_comments, task_answers, task_questions, task_moves, task_links, task_people, tasks;
