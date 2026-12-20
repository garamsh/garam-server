-- Mailing an invitation (ADR-0359). garam keeps no address in the
-- clear: each column below holds the SHA-256 of an address folded to
-- lower case, which mail.HashOf computes.

-- The address an invitation was mailed to; null for one handed over
-- as a link.
ALTER TABLE invitations
    ADD COLUMN email_hash bytea CHECK (email_hash IS NULL OR length(email_hash) = 32);

-- Which account an address belongs to: the account that first accepted
-- an invitation mailed to it, since following the link that reached
-- that mailbox is the proof it holds the address. Every later
-- invitation to the address admits that account alone. A deleted
-- account frees its addresses.
CREATE TABLE email_bindings (
    address_hash bytea PRIMARY KEY CHECK (length(address_hash) = 32),
    user_grn     text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    bound_at     timestamptz NOT NULL
);

CREATE INDEX email_bindings_user_grn_idx ON email_bindings (user_grn);

-- The addresses garam sends nothing to again: a permanent bounce, or
-- the recipient reporting garam's mail as spam, as the mail service's
-- events say. The first record stands.
CREATE TABLE mail_suppressions (
    address_hash  bytea PRIMARY KEY CHECK (length(address_hash) = 32),
    reason        text NOT NULL CHECK (reason IN ('bounce', 'complaint')),
    suppressed_at timestamptz NOT NULL
);
