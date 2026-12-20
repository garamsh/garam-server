-- The default cluster's app, installations and instances the up removed
-- do not come back; the table of its operator does, empty.
CREATE TABLE default_cluster_operator (
    singleton    boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    operator_grn text NOT NULL REFERENCES operators (grn) ON DELETE CASCADE
);
