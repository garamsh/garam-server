-- A sender names a message before sending it, so that sending it again
-- keeps it once. The name means something to one sender writing to one
-- recipient, and is kept as long as its message is.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';
ALTER TABLE org_messages
    ADD COLUMN request_id text
        CONSTRAINT org_messages_request_id_check CHECK (request_id ~ '^[A-Za-z0-9._~-]{1,128}$');
CREATE UNIQUE INDEX org_messages_request_idx
    ON org_messages (org_grn, sender_grn, recipient_grn, to_group, request_id)
    WHERE request_id IS NOT NULL;
