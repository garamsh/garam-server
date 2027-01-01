-- ADR-0473 decision 18. A version stored before the actions were
-- divided is asked by the action its operation asked then. The default
-- is false so that a release that does not name the column, serving
-- beside this one, stores versions read as it meant them.
ALTER TABLE policy_versions
    ADD COLUMN divided boolean NOT NULL DEFAULT false;
