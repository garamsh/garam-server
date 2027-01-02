-- What a rule's write needs to be undone from the access log (ADR-0473
-- decision 10): whether the rule was active before and after, and the
-- two records an undoing ties together. A record from before holds none
-- and is not undone.
SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_records
    ADD COLUMN was_active boolean,
    ADD COLUMN is_active boolean,
    ADD COLUMN undoes bigint,
    ADD COLUMN undone_by bigint;
