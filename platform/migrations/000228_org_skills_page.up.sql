-- The page an organization's skills are written under is reserved too
-- (ADR-0429). cowork_nodes_reserved_idx keeps it one for each
-- organization.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_nodes DROP CONSTRAINT cowork_nodes_reserved_check,
    ADD CONSTRAINT cowork_nodes_reserved_check CHECK (reserved IN ('memory', 'skills'));
