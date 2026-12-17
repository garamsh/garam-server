-- An organization pins nodes of its Cowork to the top of its tree
-- (ADR-0288). A pin is not a change to the node, so it writes no
-- version, and it goes with the node.
CREATE TABLE cowork_pins (
    node_id uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    pinned_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX cowork_pins_org ON cowork_pins (org_grn, pinned_at);
