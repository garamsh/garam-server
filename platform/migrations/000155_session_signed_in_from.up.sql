-- The sign-in handoff is gone (garam ADR 0340): a web client's session
-- is opened by an authorization code instead, and ends with the
-- sign-in it was opened from as a handed-off one did. The column names
-- what it now records; its rule is unchanged, so deleting a sign-in
-- still deletes every session opened from it.
DROP TABLE session_handoffs;

ALTER TABLE sessions RENAME COLUMN handed_off_from TO signed_in_from;
ALTER TABLE sessions RENAME CONSTRAINT sessions_handed_off_from_fkey TO sessions_signed_in_from_fkey;
ALTER TABLE sessions RENAME CONSTRAINT sessions_handed_off_is_browser TO sessions_signed_in_from_is_browser;
ALTER INDEX sessions_handed_off_from_idx RENAME TO sessions_signed_in_from_idx;
