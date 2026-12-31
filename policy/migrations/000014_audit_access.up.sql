-- What the organization's one access log reads of this record
-- (ADR-0473 decisions 9, 13 and 15). A write names the bot that made
-- it for its subject, as a denial does, and either may hold the people
-- a bot of the organization was asked by. A rule's write the platform
-- made as part of a change carries that change's number, since the
-- change stands in the log in its place. A record written before this migration has no
-- asker and no mark. The constraints are not validated against the
-- records already held: a new column holds none that breaks them, and
-- an earlier record's actor is a denial's.
SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_records
    ADD COLUMN askers text[] NOT NULL DEFAULT '{}',
    ADD COLUMN part_of_change bigint,
    DROP CONSTRAINT audit_records_actor,
    ADD CONSTRAINT audit_records_actor CHECK (
        actor IS NULL
        OR (kind IN ('write', 'denial') AND octet_length(actor) <= 512)
    ) NOT VALID,
    ADD CONSTRAINT audit_records_askers CHECK (
        askers = '{}'
        OR (kind IN ('write', 'denial') AND cardinality(askers) <= 20)
    ) NOT VALID,
    ADD CONSTRAINT audit_records_part_of_change CHECK (
        part_of_change IS NULL OR (kind = 'write' AND part_of_change > 0)
    ) NOT VALID;

-- The access log pages an organization by when a record began. Its
-- count of the lines nobody caused reads by subject.
CREATE INDEX audit_access ON audit_records (org_grn, first_at, id);
CREATE INDEX audit_access_subject
    ON audit_records (org_grn, subject, first_at, id);
