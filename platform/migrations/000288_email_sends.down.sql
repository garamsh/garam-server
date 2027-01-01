SET LOCAL lock_timeout = '5s';

DROP INDEX inbox_rows_of_email_send;
DELETE FROM inbox_rows WHERE of_type IN ('email_send', 'email_stop');
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
    (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
        AND thread_id IS NULL)
    OR (kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
        AND thread_id IS NULL)
    OR (kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
        AND thread_id IS NULL)
    OR (kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL
        AND notice IS NOT NULL AND company IS NULL AND thread_id IS NULL)
    OR (kind = 'mail' AND of_type IN ('email', 'unread') AND task_id IS NULL AND company IS NULL
        AND (of_type = 'email') = (thread_id IS NOT NULL)));

-- A DROP runs no row trigger: the copies' pieces are listed for deletion
-- by deleting their rows first, while email_object_deletions stands.
DELETE FROM email_send_attachments;

DROP TABLE email_sending_states;
DROP TABLE email_returns;
DROP TABLE email_send_addresses;
DROP TABLE email_send_attachments;
DROP FUNCTION email_send_attachments_list_deletions();
DROP TABLE email_sends;
