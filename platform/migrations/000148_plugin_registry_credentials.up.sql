-- The credential an organization's plugins are read with from one
-- registry host (garam-server#29, ADR 0335): the plugin repositories it
-- added in a private registry are listed and their tags resolved with
-- it. sealed is the user name and password sealed under the platform's
-- registry credential key, bound to the organization and the host, so
-- a row's bytes open nowhere else; nothing here holds either in the
-- clear. host is lower case, with its port where it has one. The rows
-- go with their organization.
CREATE TABLE plugin_registry_credentials (
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    host       text NOT NULL CHECK (char_length(host) BETWEEN 1 AND 259 AND host = lower(host)),
    sealed     bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, host)
);
