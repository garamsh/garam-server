-- A Cowork page's or canvas's body is also kept as Yjs state, so the
-- people editing it on screen exchange Yjs updates (ADR-0338 decision
-- 1). A node's state is made from its body the first time an editor
-- joins it or pushes to it, so a node written before this migration
-- needs nothing here; SQL runs no Yjs.

-- The state folded so far, and the revision of the last update folded
-- into it.
CREATE TABLE cowork_live_states (
    node_id  uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    state    bytea NOT NULL,
    revision bigint NOT NULL CHECK (revision >= 0)
);

-- The updates after the state, in order: each editor's push, and the one
-- update a whole body written over a version is made into. They are
-- folded into the state once there are 200.
CREATE TABLE cowork_live_updates (
    node_id    uuid NOT NULL REFERENCES cowork_live_states (node_id) ON DELETE CASCADE,
    revision   bigint NOT NULL CHECK (revision > 0),
    data       bytea NOT NULL,
    editor_grn text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, revision)
);

-- A version an editor's pushes made, which their next pushes within a
-- minute take over (ADR-0338 decision 5).
ALTER TABLE cowork_node_versions
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file', 'run', 'live'));
