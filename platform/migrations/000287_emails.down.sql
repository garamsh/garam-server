-- Going down drops the list of objects to delete: the attachments stay
-- in the store under email/, which `garam cowork sweep` does not look at,
-- and are deleted by hand.
SET LOCAL lock_timeout = '5s';

DROP INDEX inbox_rows_of_email;
DELETE FROM inbox_rows WHERE kind = 'mail';
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows
    DROP CONSTRAINT inbox_rows_thread_fkey,
    DROP COLUMN thread_id;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
         OR kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
         OR kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL
         OR kind = 'event' AND of_type = 'event' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event')) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;

DROP TABLE email_take_failures;
DROP TABLE email_attachments;
DROP FUNCTION email_attachments_list_deletions();
DROP TABLE email_object_deletions;
DROP TABLE emails;
DROP TABLE email_thread_parties;
DROP TABLE email_thread_ids;
DROP TABLE email_threads;
