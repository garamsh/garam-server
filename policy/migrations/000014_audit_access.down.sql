DROP INDEX audit_access_actor;
DROP INDEX audit_access_subject;
DROP INDEX audit_access;
-- The earlier constraint admits an actor on a denial alone.
UPDATE audit_records SET actor = NULL WHERE kind = 'write';
ALTER TABLE audit_records
    DROP CONSTRAINT audit_records_part_of_change,
    DROP CONSTRAINT audit_records_askers,
    DROP CONSTRAINT audit_records_actor,
    ADD CONSTRAINT audit_records_actor CHECK (
        actor IS NULL
        OR (kind = 'denial' AND octet_length(actor) <= 512)
    ),
    DROP COLUMN part_of_change,
    DROP COLUMN askers;
