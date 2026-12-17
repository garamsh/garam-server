-- The plugin repositories an organization adds to garam's list of
-- workspace plugins its bots can be given (garam#3002, garam-bot ADR
-- 0098). A repository is `<registry>/<repository>`, no tag or digest,
-- and is not read when it is stored: listing its versions reads the
-- registry. position keeps the order the organization gave. The rows
-- go with their organization.
CREATE TABLE plugin_references (
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    repository text NOT NULL CHECK (char_length(repository) BETWEEN 1 AND 512),
    position   integer NOT NULL CHECK (position >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, repository)
);
