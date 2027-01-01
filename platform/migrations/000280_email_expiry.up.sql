-- What is deleted of email for its age (ADR-0493).
--
-- What this adds:
--   email_sends.cleared_at: when what a send that did not go said was
--       deleted. Such a row holds no content and no key's version.
--   two indexes by which what is due is found.
--
-- What this does to stored rows: nothing; every row there is holds its
-- content, as the new check asks of one with no cleared_at.
SET LOCAL lock_timeout = '5s';

ALTER TABLE email_sends
    ADD COLUMN cleared_at timestamptz,
    ALTER COLUMN content_sealed DROP NOT NULL,
    ALTER COLUMN key_version DROP NOT NULL,
    -- Only what did not go is cleared, and it keeps neither of the two.
    ADD CONSTRAINT email_sends_cleared_check CHECK (
        (cleared_at IS NULL AND content_sealed IS NOT NULL AND key_version IS NOT NULL)
        OR (cleared_at IS NOT NULL AND content_sealed IS NULL AND key_version IS NULL
            AND state IN ('refused', 'lapsed', 'failed', 'ended')));

CREATE INDEX email_sends_to_clear ON email_sends (state_at)
    WHERE state IN ('refused', 'lapsed', 'failed', 'ended') AND cleared_at IS NULL;
CREATE INDEX emails_spam ON emails (received_at) WHERE spam;
