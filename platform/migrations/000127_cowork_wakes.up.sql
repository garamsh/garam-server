-- The wakes a Cowork meeting owes the people and bots it names, due at
-- its start (ADR-0295). A write of a meeting replaces its own, and the
-- process that takes a due wake deletes it, so it is sent once.
CREATE TABLE cowork_wakes (
    node_id uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    who text NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (node_id, who)
);

CREATE INDEX cowork_wakes_at ON cowork_wakes (at);
