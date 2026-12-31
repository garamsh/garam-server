-- Going down loses, for every write, the bot that made it, who asked
-- for it and the number of the change it was part of, so the access log
-- shows such a write as a line of its own once the migration runs again.
-- A server of the earlier release writes to the newer schema as it is,
-- so rolling the server back alone needs none of this.
SET LOCAL lock_timeout = '5s';

DROP INDEX audit_access_subject;
DROP INDEX audit_access;
-- The earlier constraint admits an actor on a denial alone.
UPDATE audit_records SET actor = NULL WHERE kind = 'write' AND actor IS NOT NULL;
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
