-- Add the count of the connectings of email domains (ADR-0476).
--
-- What this adds: email_connects, a row for each connecting an
-- organization began in the last hour, whether it was refused or not.
-- The next one it begins deletes its rows that are older.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

CREATE TABLE email_connects (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    at      timestamptz NOT NULL
);
CREATE INDEX email_connects_of_org ON email_connects (org_grn, at);
