-- The actors recorded are dropped with the column: a version before
-- this migration has no field to read them into.
ALTER TABLE audit_records DROP COLUMN actor;
