-- The versions live edits made stay, as edits; the Yjs state goes, and
-- each body stays as it stands.
UPDATE cowork_node_versions SET kind = 'edit' WHERE kind = 'live';

ALTER TABLE cowork_node_versions
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file', 'run'));

DROP TABLE cowork_live_updates;
DROP TABLE cowork_live_states;
