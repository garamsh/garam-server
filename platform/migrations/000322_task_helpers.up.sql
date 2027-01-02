-- A task has helpers (garam ADR-0521), and a change row may name them as
-- the part a write changed.
--
-- What this does to stored rows: nothing. The check is widened, and no
-- row there is holds a part it refuses.
SET LOCAL lock_timeout = '5s';
ALTER TABLE task_changes DROP CONSTRAINT task_changes_parts_check,
    ADD CONSTRAINT task_changes_parts_check CHECK (cardinality(parts) >= 1 AND parts <@ ARRAY[
        'made', 'title', 'text', 'due', 'accountable', 'links', 'readers', 'move', 'question', 'answer',
        'helpers']);
