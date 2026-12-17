-- A schedule and a to-do carry fixed fields beside their drawer's
-- properties (ADR-0294): a schedule its start, end, attendees and room,
-- a to-do its assignee, the member accountable, its status, its due date
-- and its bots' runs. Each is set on every node of its type and on no
-- other; the nodes made before them take a schedule that starts when
-- they were made and a to-do planned and accountable to their author.
-- A version keeps them as the node stood, and a bot's run on a to-do is
-- a version of its own kind.
ALTER TABLE cowork_nodes
    ADD COLUMN schedule jsonb,
    ADD COLUMN todo     jsonb;

UPDATE cowork_nodes
SET schedule = jsonb_build_object('start', to_jsonb(created_at), 'attendees', '[]'::jsonb)
WHERE type = 'schedule';

UPDATE cowork_nodes
SET todo = jsonb_build_object('accountable', author_grn, 'status', 'planned', 'runs', '[]'::jsonb)
WHERE type = 'todo';

ALTER TABLE cowork_nodes
    ADD CONSTRAINT cowork_nodes_schedule_check CHECK ((type = 'schedule') = (schedule IS NOT NULL)),
    ADD CONSTRAINT cowork_nodes_todo_check CHECK ((type = 'todo') = (todo IS NOT NULL));

-- The home reads the caller's own schedules and to-dos of the whole
-- space.
CREATE INDEX cowork_nodes_schedule_idx ON cowork_nodes (org_grn) WHERE type = 'schedule';
CREATE INDEX cowork_nodes_todo_idx ON cowork_nodes (org_grn) WHERE type = 'todo';

ALTER TABLE cowork_node_versions
    ADD COLUMN schedule jsonb,
    ADD COLUMN todo     jsonb,
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file', 'run'));
