-- Going down drops the list of objects to delete: the attachments stay
-- in the store under email/, which `garam cowork sweep` does not look at,
-- and are deleted by hand.
SET LOCAL lock_timeout = '5s';

DROP INDEX inbox_rows_of_email;
DELETE FROM inbox_rows WHERE kind = 'mail';
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_thread_fkey,
    DROP CONSTRAINT inbox_rows_of_what,
    DROP COLUMN thread_id,
    DROP CONSTRAINT inbox_rows_kind_check,
    ADD CONSTRAINT inbox_rows_kind_check CHECK (kind IN ('task')),
    DROP CONSTRAINT inbox_rows_of_type_check,
    ADD CONSTRAINT inbox_rows_of_type_check CHECK (of_type IN ('move', 'comment')),
    ALTER COLUMN task_id SET NOT NULL;

DROP TABLE email_take_failures;
DROP TABLE email_attachments;
DROP FUNCTION email_attachments_list_deletions();
DROP TABLE email_object_deletions;
DROP TABLE emails;
DROP TABLE email_thread_parties;
DROP TABLE email_thread_ids;
DROP TABLE email_threads;
