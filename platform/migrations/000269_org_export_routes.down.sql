-- The rows of the Inbox about a company's files go, since the release
-- before has no such kind. Their lines of org_changes stay.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER org_change_of_row ON org_exports;

DELETE FROM inbox_rows WHERE kind = 'company';
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_of_kind,
    DROP CONSTRAINT inbox_rows_of_type_check,
    ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment')),
    DROP CONSTRAINT inbox_rows_kind_check,
    ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task')),
    DROP COLUMN company,
    ALTER COLUMN task_id SET NOT NULL;

ALTER TABLE org_export_passed DROP COLUMN on_grn;
ALTER TABLE org_exports DROP COLUMN started_at;
