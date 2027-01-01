SET LOCAL lock_timeout = '5s';

DROP FUNCTION task_old_rows_frozen CASCADE;
DROP TABLE task_move_unopened;
DROP TABLE task_held;
DROP TABLE task_move_forbidden;
DROP TABLE cowork_task_page_changes;
