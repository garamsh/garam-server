-- Administrators are told of a domain garam stopped or ended
-- (ADR-0476 decision 4).
--
-- What this adds: inbox_rows takes that event, with a notice of which
-- it was, and an index of the held email, which is looked for every
-- minute.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';
CREATE INDEX emails_held ON emails (org_grn, received_at, id) WHERE held;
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
         OR kind = 'mail' AND of_type IN ('email', 'unread') AND task_id IS NULL AND company IS NULL
         OR kind IN ('request', 'event') AND of_type = 'email_send' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'email_stop' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'email_domain' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event')
        -- A thread is named by the row of an email or of a send, and by
        -- no other.
        AND (of_type IN ('email', 'email_send')) = (thread_id IS NOT NULL)) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
