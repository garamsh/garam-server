-- Every organization's tasks are the base's from here on, and so are
-- the notices of no organization (garam-server ADR-0499). Nothing is
-- copied: a task of before is not moved, and its page stays a page.
--
-- What this does to stored rows: writes the mark of each organization
-- that has none.
SET LOCAL lock_timeout = '5s';

INSERT INTO task_moving (org_grn, moved_at)
SELECT grn, now() FROM orgs
ON CONFLICT (org_grn) DO UPDATE SET moved_at = now() WHERE task_moving.moved_at IS NULL;

UPDATE notice_moving SET moved_at = now() WHERE moved_at IS NULL;
