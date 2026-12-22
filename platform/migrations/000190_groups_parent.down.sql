-- Every team goes back to the top. No role, member or share said where a
-- team stood, so nothing else changes.
DROP INDEX groups_parent_grn_idx;
ALTER TABLE groups
    DROP CONSTRAINT groups_parent_grn_other,
    DROP CONSTRAINT groups_parent_grn_fkey,
    DROP CONSTRAINT groups_org_grn_grn_key,
    DROP COLUMN parent_grn;
