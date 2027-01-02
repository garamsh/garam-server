-- What is deleted of email for its age (ADR-0493).
--
-- What this adds:
--   email_sends.cleared_at: when what a send that did not go said was
--       deleted. Such a row holds no content and no key's version.
--   two indexes by which what is due is found.
--
-- What this does to stored rows: nothing; every row there is holds its
-- content, as the new check asks of one with no cleared_at.
--
-- Both tables are locked first, emails before email_sends. A lock that
-- is not had in 5 seconds is given up, and asked for again, 12 times in
-- all, as migration 000308 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE emails IN SHARE MODE;
            LOCK TABLE email_sends IN ACCESS EXCLUSIVE MODE;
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

ALTER TABLE email_sends
    ADD COLUMN cleared_at timestamptz,
    ALTER COLUMN content_sealed DROP NOT NULL,
    ALTER COLUMN key_version DROP NOT NULL,
    -- Only what did not go is cleared, and it keeps neither of the two.
    ADD CONSTRAINT email_sends_cleared_check CHECK (
        (cleared_at IS NULL AND content_sealed IS NOT NULL AND key_version IS NOT NULL)
        OR (cleared_at IS NOT NULL AND content_sealed IS NULL AND key_version IS NULL
            AND state IN ('refused', 'lapsed', 'failed')));

CREATE INDEX email_sends_to_clear ON email_sends (state_at)
    WHERE state IN ('refused', 'lapsed', 'failed') AND cleared_at IS NULL;
CREATE INDEX emails_spam ON emails (received_at) WHERE spam;
