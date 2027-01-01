SET LOCAL lock_timeout = '5s';

DROP INDEX emails_spam;
DROP INDEX email_sends_to_clear;

-- What a cleared send said is gone, and the shape before holds no row
-- without it.
DELETE FROM email_sends WHERE cleared_at IS NOT NULL;

ALTER TABLE email_sends
    DROP CONSTRAINT email_sends_cleared_check,
    ALTER COLUMN content_sealed SET NOT NULL,
    ALTER COLUMN key_version SET NOT NULL,
    DROP COLUMN cleared_at;
