DELETE FROM cowork_node_versions WHERE kind = 'run';

ALTER TABLE cowork_node_versions
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file')),
    DROP COLUMN todo,
    DROP COLUMN schedule;

DROP INDEX cowork_nodes_todo_idx;
DROP INDEX cowork_nodes_schedule_idx;

ALTER TABLE cowork_nodes
    DROP CONSTRAINT cowork_nodes_todo_check,
    DROP CONSTRAINT cowork_nodes_schedule_check,
    DROP COLUMN todo,
    DROP COLUMN schedule;
