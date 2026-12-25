-- What the deletion of an organization finds its messages and its bots'
-- work by, while it holds the organization's row (ADR-0422). Building an
-- index holds back writes to its table until this commits, so they are
-- built apart from the triggers of 000216, which hold back other tables.
--
-- An index calls no function of this schema that calls another, as
-- grn_org does: it is built with neither on the path.
SET LOCAL lock_timeout = '5s';

CREATE INDEX messages_recipient_org_idx ON messages (split_part(recipient_grn, '/', 1));
CREATE INDEX messages_sender_org_idx ON messages (split_part(sender_grn, '/', 1));
CREATE INDEX cowork_errand_events_org_idx ON cowork_errand_events (org_grn);
CREATE INDEX cowork_errands_org_idx ON cowork_errands (org_grn);
