-- A team may stand under one other team of its organization (ADR-0394
-- decision 15). parent_grn names it, and is null at the top, where every
-- team stands after this. The key holds the two to one organization; that
-- no circle closes and no team stands deeper than the fifth level is held
-- by the writes, under the organization's lock (LockPages).
ALTER TABLE groups
    ADD COLUMN parent_grn text,
    ADD CONSTRAINT groups_org_grn_grn_key UNIQUE (org_grn, grn),
    ADD CONSTRAINT groups_parent_grn_fkey FOREIGN KEY (org_grn, parent_grn) REFERENCES groups (org_grn, grn),
    ADD CONSTRAINT groups_parent_grn_other CHECK (parent_grn <> grn);

CREATE INDEX groups_parent_grn_idx ON groups (org_grn, parent_grn);
