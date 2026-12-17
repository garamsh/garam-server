-- The stripped consents are not restored: no version of the service
-- writes the attribute after this migration, and a rollback restores
-- the schema, not the lists.
SELECT 1;