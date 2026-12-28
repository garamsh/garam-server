SET LOCAL lock_timeout = '5s';

-- A build without these tables has no tasks of the base, and what was
-- kept in them is lost.
DROP TABLE task_moving, task_changes, task_comments, task_answers, task_questions, task_moves, task_links, task_people, tasks;
