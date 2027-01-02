-- The page a task was made in, written once as it is made: whoever reads
-- the page is shown the task's line (garam ADR-0521). It is the page's ID
-- and no word of it. The index is the listing of one page's tasks.
ALTER TABLE tasks ADD COLUMN made_in uuid;
CREATE INDEX tasks_made_in ON tasks (org_grn, made_in, made_at, id) WHERE made_in IS NOT NULL;
