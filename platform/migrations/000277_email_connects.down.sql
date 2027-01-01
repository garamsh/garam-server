-- Drop what connecting an email domain holds while it asks.
SET LOCAL lock_timeout = '5s';

ALTER TABLE email_domains
    DROP COLUMN connected_by,
    DROP COLUMN renewed_at,
    DROP COLUMN renewal_owed;

DROP TABLE email_connects;
