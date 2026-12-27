SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_records DROP CONSTRAINT audit_records_names;
ALTER TABLE audit_records DROP COLUMN name_from, DROP COLUMN name_to;
