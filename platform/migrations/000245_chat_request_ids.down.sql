-- Every message stays; a send made again is a new message once more.
SET LOCAL lock_timeout = '5s';
DROP INDEX org_messages_request_idx;
ALTER TABLE org_messages DROP COLUMN request_id;
