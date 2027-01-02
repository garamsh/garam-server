-- The email bots send (ADR-0476 decisions 11 and 14 to 18; garam
-- ADR-0482 decisions 14 to 19).
--
-- What this adds:
--   email_sends: one send from the moment it is asked. What it says and
--       to whom is sealed; the bot, the thread, when, the size, the
--       state and why it waits are not.
--   email_send_attachments: the copies made as the bot asked. Their
--       content is in the object store in sealed pieces, under a key
--       that is sealed.
--   email_send_addresses: the keyed digest of each address of a send,
--       by which limits are counted and a return is told. No thread or
--       send is referenced, so that a deleted one still counts.
--   email_returns: the addresses an organization gets no more to.
--   email_sending_states: which organization is stopped, and from when
--       its returns are counted again.
--   inbox_rows takes the kinds request and event for a send, and the
--       event that an organization's sending is stopped. The event
--       that says a bot's call was answered stays taken.
--   A trigger on bot_answerers moves the asks of sends to who answers
--       for the bot now, as 000276 does for calls.
--
-- What this does to stored rows: nothing; inbox_rows' checks are
-- widened and hold for every row there is.
--
-- The tables it changes are locked first, inbox_rows last, as its
-- writers take them. A lock that is not had in 5 seconds is given up,
-- and asked for again, 12 times in all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs, cowork_space_keys, email_threads, bot_answerers IN SHARE ROW EXCLUSIVE MODE;
            LOCK TABLE inbox_rows IN ACCESS EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

CREATE TABLE email_sends (
    -- Garam's own: the caller's id is counted for a bot alone, and this
    -- is the Message-ID's left part, the service's tag and the Inbox's.
    key            uuid PRIMARY KEY,
    id             uuid NOT NULL,
    org_grn        text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn        text NOT NULL,
    thread_id      uuid NOT NULL,
    address_id     uuid NOT NULL,
    state          text NOT NULL CHECK (state IN ('waiting', 'delayed', 'sending', 'sent', 'returned',
        'refused', 'lapsed', 'failed', 'unclear', 'ended')),
    revision       integer NOT NULL CHECK (revision >= 1),
    why            text[] NOT NULL,
    -- Who asked in the run it was asked in, as it was asked.
    asked_by       text[] NOT NULL DEFAULT '{}',
    -- It was delayed once: how it ends is then told, though nothing of
    -- it waited for a press.
    was_delayed    boolean NOT NULL DEFAULT false,
    automatic      boolean NOT NULL,
    answers_email  uuid,
    request_digest bytea NOT NULL CHECK (octet_length(request_digest) = 32),
    size           bigint NOT NULL CHECK (size >= 0),
    attachments    integer NOT NULL CHECK (attachments >= 0),
    created_at     timestamptz NOT NULL,
    -- When the state last became this one.
    state_at       timestamptz NOT NULL,
    -- The id of the send a person made of this one.
    again          uuid,
    service_id     text,
    content_sealed bytea NOT NULL,
    key_version    integer NOT NULL CHECK (key_version >= 1),
    UNIQUE (org_grn, bot_grn, id),
    UNIQUE (org_grn, key),
    FOREIGN KEY (org_grn, thread_id) REFERENCES email_threads (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT email_sends_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT email_sends_sealed_check CHECK (
        octet_length(content_sealed) >= 33 AND substring(content_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX email_sends_of_org ON email_sends (org_grn, key_version);
CREATE INDEX email_sends_of_bot ON email_sends (org_grn, bot_grn, created_at DESC, key DESC);
CREATE INDEX email_sends_of_thread ON email_sends (thread_id);
CREATE INDEX email_sends_open ON email_sends (state, state_at) WHERE state IN ('waiting', 'delayed', 'sending', 'unclear');
CREATE INDEX email_sends_of_service ON email_sends (service_id) WHERE service_id IS NOT NULL;

CREATE TABLE email_send_attachments (
    send_key        uuid NOT NULL,
    number          integer NOT NULL CHECK (number >= 0),
    org_grn         text NOT NULL,
    size            bigint NOT NULL CHECK (size >= 0),
    -- The content's name in the store: one sent again names the same.
    copy            uuid NOT NULL,
    what_sealed     bytea NOT NULL,
    file_key_sealed bytea NOT NULL,
    key_version     integer NOT NULL CHECK (key_version >= 1),
    PRIMARY KEY (send_key, number),
    FOREIGN KEY (org_grn, send_key) REFERENCES email_sends (org_grn, key) ON DELETE CASCADE,
    CONSTRAINT email_send_attachments_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT email_send_attachments_sealed_check CHECK (
        octet_length(what_sealed) >= 33 AND substring(what_sealed FOR 5) = '\x01'::bytea || int4send(key_version)
        AND octet_length(file_key_sealed) >= 33 AND substring(file_key_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX email_send_attachments_copy ON email_send_attachments (copy, number);
CREATE INDEX email_send_attachments_of_org ON email_send_attachments (org_grn, key_version);

CREATE FUNCTION email_send_attachments_list_deletions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO email_object_deletions (object, org_grn, due_from)
    SELECT 'email-send/' || OLD.copy || '/' || OLD.number || '/' || n, OLD.org_grn, now()
    FROM generate_series(0, (OLD.size + 4194303) / 4194304 - 1) AS n
    WHERE NOT EXISTS (SELECT 1 FROM email_send_attachments o WHERE o.copy = OLD.copy AND o.number = OLD.number)
    ON CONFLICT (object) DO UPDATE SET due_from = now();
    RETURN NULL;
END $$;

CREATE TRIGGER email_send_attachments_list_deletions AFTER DELETE ON email_send_attachments
    FOR EACH ROW EXECUTE FUNCTION email_send_attachments_list_deletions();

CREATE TABLE email_send_addresses (
    send_key       uuid NOT NULL,
    number         integer NOT NULL CHECK (number >= 0),
    org_grn        text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn        text NOT NULL,
    address_digest bytea NOT NULL CHECK (octet_length(address_digest) = 32),
    -- When it was counted in the limits; what waits is not yet.
    counted_at     timestamptz,
    -- suppressed is what the service did not try to send: it is not
    -- counted towards a stop.
    returned       text CHECK (returned IN ('bounce', 'complaint', 'suppressed')),
    -- The service's ID of the notification that said it, by which one
    -- report of several addresses counts once.
    report         text,
    PRIMARY KEY (send_key, number)
);
CREATE INDEX email_send_addresses_counted ON email_send_addresses (org_grn, counted_at DESC) WHERE counted_at IS NOT NULL;
CREATE INDEX email_send_addresses_deployment ON email_send_addresses (counted_at) WHERE counted_at IS NOT NULL;

CREATE TABLE email_returns (
    org_grn        text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    address_digest bytea NOT NULL CHECK (octet_length(address_digest) = 32),
    kind           text NOT NULL CHECK (kind IN ('bounce', 'complaint')),
    at             timestamptz NOT NULL,
    -- A report that named several addresses, of which the service does
    -- not know which reported: an administrator may take it off.
    estimated      boolean NOT NULL DEFAULT false,
    PRIMARY KEY (org_grn, address_digest)
);

CREATE TABLE email_sending_states (
    org_grn    text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    stopped_at timestamptz,
    resumed_at timestamptz
);

ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
         OR kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
         OR kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL
         OR kind = 'event' AND of_type = 'event' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL
         -- What tells a bot that what it asked was answered.
         OR kind = 'event' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL
         OR kind = 'mail' AND of_type IN ('email', 'unread') AND task_id IS NULL AND company IS NULL
         OR kind IN ('request', 'event') AND of_type = 'email_send' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'email_stop' AND task_id IS NULL AND company IS NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event')
        -- A thread is named by the row of an email or of a send, and by
        -- no other.
        AND (of_type IN ('email', 'email_send')) = (thread_id IS NOT NULL)) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
-- One row of a kind for a send on one list.
CREATE UNIQUE INDEX inbox_rows_of_email_send ON inbox_rows (owner_grn, org_grn, of_id, kind)
    WHERE of_type = 'email_send';

-- Who answers for the bot has the sends that ask for a press in their
-- Inbox, however they came to answer. A registration's owner answers,
-- whatever this row says. The organization's mailbox lock keeps a send
-- being written from being missed.
CREATE FUNCTION email_sends_of_answerer_moved() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.person_grn = NEW.person_grn THEN
        RETURN NULL;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('email mailboxes ' || NEW.org_grn, 0));
    IF EXISTS (SELECT 1 FROM registered_bots r WHERE r.grn = NEW.bot_grn AND r.state = 'active') THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        DELETE FROM inbox_rows i USING email_sends s
        WHERE i.owner_grn = OLD.person_grn AND i.org_grn = NEW.org_grn AND i.of_type = 'email_send'
          AND i.kind = 'request' AND i.of_id = s.key AND s.org_grn = NEW.org_grn AND s.bot_grn = NEW.bot_grn;
    END IF;
    INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, thread_id, of_type, of_id)
    SELECT NEW.person_grn, s.org_grn, 'request', s.bot_grn || '/email-thread/' || s.thread_id, s.thread_id,
        'email_send', s.key
    FROM email_sends s
    WHERE s.org_grn = NEW.org_grn AND s.bot_grn = NEW.bot_grn AND s.state IN ('waiting', 'unclear')
      AND EXISTS (SELECT 1 FROM cowork_parties p
          WHERE p.org_grn = NEW.org_grn AND p.grn = NEW.person_grn AND p.active)
    ON CONFLICT DO NOTHING;
    RETURN NULL;
END
$$;
CREATE TRIGGER email_sends_of_answerer_moved AFTER INSERT OR UPDATE OF person_grn ON bot_answerers
    FOR EACH ROW EXECUTE FUNCTION email_sends_of_answerer_moved();
