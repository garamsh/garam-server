-- What the organization's one access log reads of this record
-- (ADR-0473 decisions 9, 13 and 15). A write names the bot that made
-- it for its subject, as a denial does, and either may hold the people
-- a bot of the organization was asked by. A rule's write the platform
-- made as part of a change carries a mark, since the change stands in
-- the log in its place. A record written before this migration has no
-- asker and no mark.
ALTER TABLE audit_records
    ADD COLUMN askers text[] NOT NULL DEFAULT '{}',
    ADD COLUMN part_of_change boolean NOT NULL DEFAULT false,
    DROP CONSTRAINT audit_records_actor,
    ADD CONSTRAINT audit_records_actor CHECK (
        actor IS NULL
        OR (kind IN ('write', 'denial') AND octet_length(actor) <= 512)
    ),
    ADD CONSTRAINT audit_records_askers CHECK (
        askers = '{}' OR kind IN ('write', 'denial')
    ),
    ADD CONSTRAINT audit_records_part_of_change CHECK (
        NOT part_of_change OR kind = 'write'
    );

-- The access log pages an organization by when a record began, and
-- may ask one subject's or one bot's.
CREATE INDEX audit_access ON audit_records (org_grn, first_at, id);
CREATE INDEX audit_access_subject
    ON audit_records (org_grn, subject, first_at, id);
CREATE INDEX audit_access_actor
    ON audit_records (org_grn, actor, first_at, id) WHERE actor IS NOT NULL;
