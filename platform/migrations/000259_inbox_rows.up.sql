-- The rows of the Inbox (garam ADR-0475 decisions 9 to 11; garam-server
-- ADR-0467 decision 12).
--
-- What this adds:
--   inbox_rows: one thing that came to one reader, written in the
--       transaction of what made it and not written again but for the
--       reader's three marks. It holds no turn, no title and no word:
--       link is what it opens, and of_type and of_id what it is of.
--
-- A task's rows go with their task. There is no kind but task, whose
-- rows are the ones something writes.
--
-- What this does to stored rows: nothing, the table is new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE inbox_rows (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    seq       bigint GENERATED ALWAYS AS IDENTITY,
    owner_grn text NOT NULL,
    org_grn   text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    kind      text NOT NULL CHECK (kind IN ('task')),
    link      text NOT NULL CHECK (link <> '' AND strpos(link, '#') = 0),
    task_id   uuid NOT NULL,
    of_type   text NOT NULL CHECK (of_type IN ('move', 'comment')),
    of_id     uuid NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    read_at   timestamptz,
    done_at   timestamptz,
    later     timestamptz,
    UNIQUE (owner_grn, org_grn, task_id, of_type, of_id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);
CREATE INDEX inbox_rows_of_owner ON inbox_rows (owner_grn, seq DESC);
CREATE INDEX inbox_rows_of_task ON inbox_rows (org_grn, task_id);
