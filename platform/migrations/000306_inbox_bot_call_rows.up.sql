-- A bot has a row of the Inbox for each call it asked, once the asks of
-- a run are answered (ADR-0477 decision 10): an `event` of a `call`.
--
-- What this does to stored rows: nothing; no row of inbox_rows changes.
SET LOCAL lock_timeout = '5s';

ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
         OR kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
         OR kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL
         OR kind = 'event' AND of_type = 'event' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL
         -- What tells a bot that what it asked was answered.
         OR kind = 'event' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL
         OR kind = 'mail' AND of_type IN ('email', 'unread') AND task_id IS NULL AND company IS NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event')
        -- A thread is named by the row of an email and by no other.
        AND (of_type = 'email') = (thread_id IS NOT NULL)) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
