-- A message to a bot sent by `sendDirectMessage` is the bot's mail
-- (garam ADR-0498 decision 2), which has no name for the send.
--
-- What this adds:
--   direct_message_mail: the request id a sender gave a piece of mail,
--   which makes it once. It holds no words and goes with the mail.
--   A trigger that sets the outside mark of what a bot sends a person.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

CREATE TABLE direct_message_mail (
    org_grn       text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    sender_grn    text NOT NULL,
    request_id    text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 128),
    -- The address the send named, which for a member's bot is its seat.
    recipient_grn text NOT NULL,
    mail_id       text NOT NULL REFERENCES registered_bot_mail (id) ON DELETE CASCADE,
    PRIMARY KEY (org_grn, sender_grn, request_id)
);
CREATE INDEX direct_message_mail_mail_idx ON direct_message_mail (mail_id);

-- A person's words to a person are read by nobody else, so a bot's
-- alone are marked. What garam cannot tell is outside.
CREATE FUNCTION direct_messages_mark() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.outside := coalesce(words_mark(NEW.org_grn), true);
    RETURN NEW;
END
$$;
CREATE TRIGGER direct_messages_mark BEFORE INSERT ON direct_messages
    FOR EACH ROW WHEN (split_part(NEW.sender_grn, '/', 3) <> 'user')
    EXECUTE FUNCTION direct_messages_mark();
