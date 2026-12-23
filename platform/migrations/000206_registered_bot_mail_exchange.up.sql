-- Whom somebody exchanged mail with lately comes first among their
-- contacts (ADR-0394 decision 3), and is read at each list and search.
-- The indexes there are hold the mail not taken and the answers alone.
SET LOCAL lock_timeout = '5s';
CREATE INDEX registered_bot_mail_bot_created_idx ON registered_bot_mail (bot_grn, created_at);
CREATE INDEX registered_bot_mail_person_created_idx ON registered_bot_mail (person_grn, created_at);
