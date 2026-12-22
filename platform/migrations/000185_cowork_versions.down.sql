-- Takes back 000185. The names, causes and notes of versions, the
-- changes, the writing marks and the notices go; no page and no version
-- does. A version of a kind the older release does not know becomes an
-- edit, and the updates a fold took in go, as that release deletes
-- them.

LOCK TABLE cowork_nodes, cowork_node_versions, cowork_live_states, cowork_live_updates IN SHARE ROW EXCLUSIVE MODE;

DROP TABLE cowork_notices;
DROP TABLE cowork_bot_writes;
DROP TABLE cowork_block_marks;
DROP TABLE cowork_live_checkpoints;
DROP TABLE cowork_changes;

DROP INDEX cowork_live_updates_editor_idx;
DELETE FROM cowork_live_updates u USING cowork_live_states s
WHERE s.node_id = u.node_id AND u.revision <= s.revision;

UPDATE cowork_node_versions SET kind = 'edit' WHERE kind IN ('properties', 'sheet', 'revert', 'takeBack');
ALTER TABLE cowork_node_versions
    DROP COLUMN opened_at,
    DROP COLUMN name,
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file', 'run', 'live'));
