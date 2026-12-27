-- What this does to stored rows: the draft keys are dropped. Writing a
-- browser sealed with one no longer opens, and its person is made a new
-- key at the next asking.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER space_key_kept_for_draft_keys ON cowork_space_keys;
DROP FUNCTION space_key_kept_for_draft_keys();
DROP TABLE cowork_draft_keys;
