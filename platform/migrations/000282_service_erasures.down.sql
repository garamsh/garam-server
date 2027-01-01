SET LOCAL lock_timeout = '5s';
DROP INDEX inbox_rows_at;
ALTER TABLE org_deletions DROP COLUMN erasing_at, DROP COLUMN erasing_by;
DROP TABLE service_erasures;
