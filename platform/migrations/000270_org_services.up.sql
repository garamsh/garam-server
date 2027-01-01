-- Which services an organization has turned off (garam ADR-0475
-- decision 16; garam-server ADR-0467 decision 14).
--
-- What this adds:
--   org_services: a service of an organization that somebody changed,
--       with whether it is on, who changed it and when. No row is on.
--
-- What this does to stored rows: nothing, the table is new, so every
-- organization has every service on.
SET LOCAL lock_timeout = '5s';

CREATE TABLE org_services (
    org_grn     text        NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (name IN ('cowork')),
    switched_on boolean     NOT NULL,
    changed_by  text        NOT NULL,
    changed_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, name)
);

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON org_services
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('name');
