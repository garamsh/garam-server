-- An owner asks for a company's file and downloads it, and who runs the
-- company is told (ADR-0479 decisions 2 and 8).
--
-- What this adds:
--   org_exports.started_at: when its first try began.
--   org_export_passed.on_grn: the page or the task a comment that was
--       left out is on, which is what opens it.
--   inbox_rows of the kind company, which are of no task: of_id is what
--       was done something with, a company's file here, and company what
--       was done. Who did it is read from the file's row.
--   a line of org_changes for each write a request makes of a file.
--
-- What this does to stored rows: nothing. Every row of inbox_rows there
-- is is a task's, and no file was ever asked for. A server of the
-- release before writes the rows of tasks as it did.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_exports ADD COLUMN started_at timestamptz;

ALTER TABLE org_export_passed ADD COLUMN on_grn text CHECK (on_grn <> '');

ALTER TABLE inbox_rows
    ALTER COLUMN task_id DROP NOT NULL,
    ADD COLUMN company text CHECK (company IN ('export_asked', 'export_downloaded', 'export_failed')),
    DROP CONSTRAINT inbox_rows_kind_check,
    ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task', 'company')),
    DROP CONSTRAINT inbox_rows_of_type_check,
    ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment', 'company')),
    ADD CONSTRAINT inbox_rows_of_kind CHECK (
        (kind = 'task') = (task_id IS NOT NULL)
        AND (kind = 'company') = (company IS NOT NULL)
        AND (kind = 'company') = (of_type = 'company'));

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE ON org_exports
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
