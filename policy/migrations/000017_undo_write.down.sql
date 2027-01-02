ALTER TABLE audit_records
    DROP COLUMN was_active,
    DROP COLUMN is_active,
    DROP COLUMN undoes,
    DROP COLUMN undone_by;
