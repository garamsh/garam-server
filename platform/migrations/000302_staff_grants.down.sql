-- What this loses: every grant to garam's staff, and every line of what
-- they read. Their lines of org_changes stay.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER staff_grant_owner_left ON org_members;
DROP FUNCTION staff_grant_owner_left();
DELETE FROM inbox_rows WHERE company IN ('staff_allowed', 'staff_changed', 'staff_ended');
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_company_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_company_check
    CHECK (company IN ('export_asked', 'export_downloaded', 'export_failed'));
DROP TABLE staff_reads;
DROP TABLE staff_grant_scopes;
DROP TABLE staff_grants;
DROP FUNCTION staff_grants_begin();
DROP FUNCTION staff_grants_only_end();
DROP FUNCTION staff_grant_scopes_with_grant();
DROP FUNCTION staff_grant_scopes_stay();
DROP FUNCTION staff_rows_stay();
DROP FUNCTION staff_rows_not_emptied();
