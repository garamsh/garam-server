SET LOCAL lock_timeout = '5s';
-- The release before knows no erasing: a deletion that was one lapses as
-- any other does, and its owner asks again.
UPDATE org_deletions SET expires_at = now() + interval '10 minutes' WHERE erasing_at IS NOT NULL;
DROP INDEX inbox_rows_at;
ALTER TABLE org_deletions DROP COLUMN erasing_at, DROP COLUMN erasing_by;
DROP TABLE service_erasures;
