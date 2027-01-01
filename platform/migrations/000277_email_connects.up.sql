-- Add what connecting an email domain holds while it asks the mail
-- service and the DNS (ADR-0476).
--
-- What this adds: email_connects, a row for each time garam asks the
-- mail service of a name: a connecting, a taking off or a making
-- again. A row counts the connecting by the hour, holds the name while
-- it is asked, and stays until the name is settled. To email_domains,
-- who connected a row, and when its name was last made again.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

-- org_grn and by_grn are empty where garam asks of its own accord.
-- The table names no organization's row, so that deleting one leaves a
-- name to settle and a count to hold.
CREATE TABLE email_connects (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL,
    by_grn       text NOT NULL,
    name         text NOT NULL,
    at           timestamptz NOT NULL,
    asking_until timestamptz,
    unsettled    boolean NOT NULL DEFAULT true,
    counted      boolean NOT NULL
);
CREATE INDEX email_connects_of_name ON email_connects (name);
CREATE INDEX email_connects_at ON email_connects (at);

ALTER TABLE email_domains
    ADD COLUMN connected_by text NOT NULL DEFAULT '',
    ADD COLUMN renewed_at timestamptz,
    ADD COLUMN renewal_owed boolean NOT NULL DEFAULT false;
