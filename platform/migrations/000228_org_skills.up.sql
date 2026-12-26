-- What an organization has applied of its skills (garam ADR-0429).
-- Bots are given these rows and never the page, so no key leads to
-- cowork_nodes: the page is deleted and the skill stays. A row is made
-- at the first application.
SET LOCAL lock_timeout = '5s';

CREATE TABLE org_skills (
    page_id    uuid PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    switched_on boolean NOT NULL,
    version    integer NOT NULL CHECK (version > 0),
    to_all     boolean NOT NULL,
    teams      text[] NOT NULL,
    changed_by text NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX org_skills_of_org ON org_skills (org_grn);

-- Every applied version, which is never rewritten but to seal it under
-- a newer key. name, summary and body are sealed under the
-- organization's space key and are never in plaintext; org_grn names
-- that key's owner where the page is gone. The foreign key to
-- cowork_space_keys keeps the version a row is sealed under, from a
-- server too that does not know this table. It is NO ACTION, so an
-- organization goes with its skills and its keys at once.
CREATE TABLE org_skill_versions (
    page_id      uuid NOT NULL REFERENCES org_skills (page_id) ON DELETE CASCADE,
    version      integer NOT NULL CHECK (version > 0),
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_version integer NOT NULL,
    applied_by   text NOT NULL,
    applied_at   timestamptz NOT NULL DEFAULT now(),
    key_version  integer NOT NULL CHECK (key_version > 0),
    name         bytea NOT NULL,
    summary      bytea NOT NULL,
    body         bytea NOT NULL,
    PRIMARY KEY (page_id, version),
    CONSTRAINT org_skill_versions_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version)
);
CREATE INDEX org_skill_versions_of_org ON org_skill_versions (org_grn, key_version);

-- What was done to an organization's skills: the page and the version,
-- and nothing of a text.
CREATE TABLE audit_skill_events (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_id uuid NOT NULL,
    version integer NOT NULL,
    event   text NOT NULL CHECK (event IN ('applied', 'changed', 'deleted')),
    at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_skill_events_of_org ON audit_skill_events (org_grn, id);
