-- A person's installation of garam-default-cluster holds one instance
-- (ADR-0250 decision 2); a person's installation of garam-bot-connector
-- is the cluster they registered and holds as many as the app's instance
-- setting admits (ADR-0254). The unique index named the first only
-- through the user column, so it is narrowed to the installation of the
-- default cluster, the one whose GRN ends in the app's slug.
DROP INDEX instances_user_installation_unique;
CREATE UNIQUE INDEX instances_user_installation_unique ON instances (installation_grn)
    WHERE user_grn IS NOT NULL AND installation_grn LIKE '%/iam/installation/garam-default-cluster';
