-- An organization's chat: what its members and bots say to each other,
-- and to a group (ADR-0274). The model is the desktop hub's chat
-- (ADR-0219 decision 8): a message has a sender, a recipient, a body and
-- the message it answers, and a bot and a person are the same kind of
-- participant. A participant is a member, an agent or an active
-- registered bot of the organization, kept as a GRN the store checked
-- when the message was written, not a foreign key, so a member who
-- leaves leaves their words in the conversations they took part in.
--
-- A message goes to one participant, or to a group, whose members all
-- read it. seq orders the messages of the whole table, which a read mark
-- compares against; the store takes an organization's lock before it
-- inserts, so within one organization seq is also the order the messages
-- were committed in, and a mark never passes one that has yet to commit.
CREATE TABLE org_messages (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    seq           bigint GENERATED ALWAYS AS IDENTITY,
    org_grn       text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    sender_grn    text NOT NULL,
    recipient_grn text NOT NULL,
    to_group      boolean NOT NULL DEFAULT false,
    body          text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 32768),
    replied_to    uuid REFERENCES org_messages (id) ON DELETE SET NULL,
    sent_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (seq)
);

CREATE INDEX org_messages_recipient_idx ON org_messages (org_grn, recipient_grn, seq);
CREATE INDEX org_messages_sender_idx ON org_messages (org_grn, sender_grn, seq);

-- How far a participant has read one conversation: the conversation is
-- named by the other participant, or by the group. The unread messages
-- are those after read_seq that the reader did not send.
CREATE TABLE org_chat_reads (
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    reader_grn   text NOT NULL,
    conversation text NOT NULL,
    read_seq     bigint NOT NULL,
    PRIMARY KEY (org_grn, reader_grn, conversation)
);

-- When a member joined a group, so that a group's unread count starts
-- there: what was said before is readable but is not news. A member
-- already in a group when this runs joined before the first message
-- there could be.
ALTER TABLE group_members ADD COLUMN joined_at timestamptz NOT NULL DEFAULT now();
