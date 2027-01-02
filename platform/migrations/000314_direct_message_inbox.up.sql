-- A message between two of an organization has a row in its
-- recipient's Inbox (garam ADR-0498 decision 8).
--
-- What this adds: inbox_rows takes the kind mail of a direct message,
-- whose of_id is the message's id. The row holds no word of it.
--
-- What this does to stored rows: nothing; the check is widened and
-- holds for every row there is.
--
-- A lock that is not had in 5 seconds is given up, and asked for again,
-- 12 times in all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE inbox_rows IN ACCESS EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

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
         OR kind = 'mail' AND of_type IN ('email', 'unread', 'direct') AND task_id IS NULL AND company IS NULL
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
