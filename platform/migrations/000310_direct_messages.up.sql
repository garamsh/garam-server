-- Messages between two of an organization (garam ADR-0498): people to
-- people, and what a bot sends a person. A message to a bot is its mail
-- and is kept there.
--
-- What this adds:
--   direct_messages: one row a message, whose body is sealed under its
--   organization's key and is never in plaintext.
--   Triggers that delete a bot's messages as it goes. Those between two
--   people stay with whoever stays, whoever deletes their account
--   (ADR-0498 decisions 9 and 10).
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

CREATE TABLE direct_messages (
    id            uuid        PRIMARY KEY,
    org_grn       text        NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- Addresses. No key refers to users: a message stays with the other
    -- one after an account is deleted.
    sender_grn    text        NOT NULL,
    recipient_grn text        NOT NULL,
    -- The sender's name for the send, which makes it once.
    request_id    text        NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 128),
    body_sealed   bytea       NOT NULL,
    key_version   integer     NOT NULL,
    outside       boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (sender_grn <> recipient_grn),
    CONSTRAINT direct_messages_sealed_check CHECK (
        key_version > 0 AND octet_length(body_sealed) >= 34
        AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE UNIQUE INDEX direct_messages_request_idx ON direct_messages (org_grn, sender_grn, request_id);
-- One conversation, whichever of the two wrote.
CREATE INDEX direct_messages_conversation_idx ON direct_messages
    (org_grn, least(sender_grn, recipient_grn), greatest(sender_grn, recipient_grn), created_at, id);
-- What one sent of late, which is counted against the limit.
CREATE INDEX direct_messages_sender_idx ON direct_messages (sender_grn, created_at);
CREATE INDEX direct_messages_recipient_idx ON direct_messages (recipient_grn);

CREATE FUNCTION direct_messages_clear(p_who text) RETURNS void
LANGUAGE sql VOLATILE AS $$
    DELETE FROM direct_messages WHERE sender_grn = p_who;
    DELETE FROM direct_messages WHERE recipient_grn = p_who;
$$;
CREATE FUNCTION direct_messages_clear_row() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_bot text;
BEGIN
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
            v_bot := 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id;
            IF bot_is(v_bot, 'declared') THEN
                PERFORM direct_messages_clear(v_bot);
            END IF;
        END IF;
    ELSE
        PERFORM direct_messages_clear(OLD.grn);
        -- A member's bot is at its seat's address.
        PERFORM direct_messages_clear(replace(OLD.grn, '/iam/bot/reg-', '/iam/seat/'));
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER direct_messages_clear_registration AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION direct_messages_clear_row();
CREATE TRIGGER direct_messages_clear_seat AFTER DELETE ON bot_seats
    FOR EACH ROW EXECUTE FUNCTION direct_messages_clear_row();
CREATE TRIGGER direct_messages_clear_declaration AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION direct_messages_clear_row();
