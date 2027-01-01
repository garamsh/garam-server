-- The files themselves stay in the store with nothing that opens them:
-- their keys go with the rows.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER org_export_owner_left ON org_members;
DROP TABLE org_export_passed, org_export_pieces, org_exports, org_export_object_deletions;
DROP FUNCTION org_export_owner_left();
DROP FUNCTION org_export_ended();
DROP FUNCTION org_export_pieces_list_deletions();
