-- The check stands as it did before migration 000321 for what is written
-- from now on. A row that names the helpers stays.
SET LOCAL lock_timeout = '5s';
ALTER TABLE task_changes DROP CONSTRAINT task_changes_parts_check,
    ADD CONSTRAINT task_changes_parts_check CHECK (cardinality(parts) >= 1 AND parts <@ ARRAY[
        'made', 'title', 'text', 'due', 'accountable', 'links', 'readers', 'move', 'question', 'answer']) NOT VALID;
