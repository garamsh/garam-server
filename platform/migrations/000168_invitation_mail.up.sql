-- Mailing an invitation (ADR-0359). garam keeps no address in the
-- clear: each address column below holds the SHA-256 of an address
-- folded to lower case, which mail.HashOf computes.

-- The address an invitation was mailed to; null for one handed over
-- as a link.
ALTER TABLE invitations
    ADD COLUMN email_hash bytea CHECK (email_hash IS NULL OR length(email_hash) = 32);

-- The address a user signs in with, where the provider verified it,
-- as of the user's last sign-in. An invitation mailed to another
-- address refuses that user. A user with no row holds no verified
-- address.
CREATE TABLE sign_in_addresses (
    user_grn     text PRIMARY KEY REFERENCES users (grn) ON DELETE CASCADE,
    address_hash bytea NOT NULL CHECK (length(address_hash) = 32),
    recorded_at  timestamptz NOT NULL
);

-- The addresses garam sends nothing to again: a permanent bounce, or
-- the recipient reporting garam's mail as spam, as the mail service's
-- events say. The first record stands.
CREATE TABLE mail_suppressions (
    address_hash  bytea PRIMARY KEY CHECK (length(address_hash) = 32),
    reason        text NOT NULL CHECK (reason IN ('bounce', 'complaint')),
    suppressed_at timestamptz NOT NULL
);

-- Each invitation an organization mailed, kept for the hour its
-- sending bound counts. Rows older than that are pruned as new ones
-- are written.
CREATE TABLE invitation_mail_sends (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    sent_at timestamptz NOT NULL
);

CREATE INDEX invitation_mail_sends_org_grn_sent_at_idx ON invitation_mail_sends (org_grn, sent_at);
