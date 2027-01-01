-- The move of an organization's tasks out of Cowork's tables (garam
-- ADR-0475; garam-server ADR-0467 decisions 17 and 18).
--
-- What this adds:
--   task_held: a moved task nobody may see yet, that of a page in the
--       trash or one nobody may read. It has no task_people row, so no
--       route answers it.
--   task_move_unopened: a page that did not open, which gave no task.
--
-- What this does to stored rows: nothing, the tables are new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE task_held (
    org_grn text NOT NULL,
    task_id uuid NOT NULL,
    PRIMARY KEY (org_grn, task_id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);

CREATE TABLE task_move_unopened (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_id uuid NOT NULL,
    PRIMARY KEY (org_grn, page_id)
);
