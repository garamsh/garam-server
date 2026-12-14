-- Mail an administrator sends to every member of an organization
-- (ADR-0282). The mail is one row and each member it reached is one row
-- of org_mail_recipients, written with it, so a member who joins later
-- does not read what was sent before and a member who leaves keeps what
-- they were sent. The sender is kept as a GRN, not a foreign key, so the
-- mail outlives a sender who has since left.
CREATE TABLE org_mail (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    sender_grn text NOT NULL,
    subject    text NOT NULL CHECK (char_length(subject) BETWEEN 1 AND 200),
    body       text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 32768),
    sent_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX org_mail_org_idx ON org_mail (org_grn, sent_at DESC);

CREATE TABLE org_mail_recipients (
    mail_id  uuid NOT NULL REFERENCES org_mail (id) ON DELETE CASCADE,
    user_grn text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    sent_at  timestamptz NOT NULL,
    PRIMARY KEY (mail_id, user_grn)
);

CREATE INDEX org_mail_recipients_user_idx ON org_mail_recipients (user_grn, sent_at DESC);
