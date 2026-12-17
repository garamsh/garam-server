-- The deleted supervisors are not restored: no version of the service
-- after this migration admits the type, and a rollback restores the
-- schema, not the rows.
SELECT 1;
