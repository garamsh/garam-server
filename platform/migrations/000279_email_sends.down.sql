SET LOCAL lock_timeout = '5s';

DROP INDEX inbox_rows_of_email_send;
DELETE FROM inbox_rows WHERE of_type IN ('email_send', 'email_stop');
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_kind_check,
    ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task', 'mail')),
    DROP CONSTRAINT inbox_rows_of_type_check,
    ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment', 'email', 'unread')),
    DROP CONSTRAINT inbox_rows_of_what,
    ADD CONSTRAINT inbox_rows_of_what CHECK (
        (kind = 'task') = (task_id IS NOT NULL) AND (of_type = 'email') = (thread_id IS NOT NULL)
        AND (kind = 'mail') = (of_type IN ('email', 'unread')));

-- A DROP runs no row trigger: the copies' pieces are listed for deletion
-- by deleting their rows first, while email_object_deletions stands.
DELETE FROM email_send_attachments;

DROP TABLE email_sending_states;
DROP TABLE email_returns;
DROP TABLE email_send_addresses;
DROP TABLE email_send_attachments;
DROP FUNCTION email_send_attachments_list_deletions();
DROP TABLE email_sends;
