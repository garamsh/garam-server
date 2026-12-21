-- A denial names the bot its question was asked for (ADR-0362
-- decision 6, ADR-0366): `actor` is that bot's GRN, held to the bound
-- the other fields of a denial are, and only a denial carries one. A
-- record written before this migration names none.
ALTER TABLE audit_records
    ADD COLUMN actor text,
    ADD CONSTRAINT audit_records_actor CHECK (
        actor IS NULL
        OR (kind = 'denial' AND octet_length(actor) <= 512)
    );
