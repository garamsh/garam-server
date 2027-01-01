-- The email that came for bots (ADR-0476 decisions 8, 9 and 11; garam
-- ADR-0482 decisions 10 to 13).
--
-- What this adds:
--   email_threads: one bot's exchange. email_thread_ids holds the IDs
--       garam kept, by which an email joins a thread, and
--       email_thread_parties who wrote or was sent an email of it, both
--       as keyed digests.
--   emails: one row an email. What it says and to whom is sealed; the
--       bot, the thread, when, the size and the judgement are not.
--   email_attachments: the parts that are not text. Their content is in
--       the object store in sealed pieces, under a key that is sealed.
--   email_object_deletions: the objects of the store that no email holds
--       any longer, or not yet.
--   email_take_failures: an email that was worked on and is not kept,
--       and how often it could not be read.
--   inbox_rows takes the kind mail: a row of an email goes with its
--       thread, and a row of one that could not be read has none.
--
-- What this does to stored rows: nothing; inbox_rows' checks are
-- widened and hold for every row there is.
SET LOCAL lock_timeout = '5s';

CREATE TABLE email_threads (
    id         uuid PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    created_at timestamptz NOT NULL,
    last_at    timestamptz NOT NULL,
    UNIQUE (org_grn, id)
);
CREATE INDEX email_threads_of_bot ON email_threads (org_grn, bot_grn, last_at DESC);

CREATE TABLE email_thread_ids (
    org_grn   text NOT NULL,
    bot_grn   text NOT NULL,
    id_digest bytea NOT NULL CHECK (octet_length(id_digest) = 32),
    thread_id uuid NOT NULL,
    PRIMARY KEY (org_grn, bot_grn, id_digest),
    FOREIGN KEY (org_grn, thread_id) REFERENCES email_threads (org_grn, id) ON DELETE CASCADE
);
CREATE INDEX email_thread_ids_of_thread ON email_thread_ids (thread_id);

CREATE TABLE email_thread_parties (
    org_grn        text NOT NULL,
    thread_id      uuid NOT NULL,
    address_digest bytea NOT NULL CHECK (octet_length(address_digest) = 32),
    PRIMARY KEY (thread_id, address_digest),
    FOREIGN KEY (org_grn, thread_id) REFERENCES email_threads (org_grn, id) ON DELETE CASCADE
);

CREATE TABLE emails (
    id                  uuid PRIMARY KEY,
    org_grn             text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn             text NOT NULL,
    -- NULL of a held one, which is in no thread.
    thread_id           uuid,
    address_id          uuid NOT NULL,
    source_id           text NOT NULL CHECK (source_id <> ''),
    received_at         timestamptz NOT NULL,
    size                bigint NOT NULL CHECK (size >= 0),
    attachments         integer NOT NULL CHECK (attachments >= 0),
    spam                boolean NOT NULL,
    virus               boolean NOT NULL,
    sender_known        boolean NOT NULL,
    automatic           boolean NOT NULL,
    cut                 boolean NOT NULL,
    attachments_dropped boolean NOT NULL,
    -- Kept, and starts nothing: the bot had one of this Message-ID and
    -- sender already.
    repeated            boolean NOT NULL,
    -- Came while its domain was stopped: no list has it.
    held                boolean NOT NULL,
    -- When garam kept it, which the bounds of an hour count by.
    kept_at             timestamptz NOT NULL,
    -- Whether the source's virus check answered, and whether a signature
    -- that makes the sender known covers the subject.
    virus_checked       boolean NOT NULL,
    subject_signed      boolean NOT NULL,
    message_digest      bytea CHECK (octet_length(message_digest) = 32),
    content_sealed      bytea NOT NULL,
    key_version         integer NOT NULL CHECK (key_version >= 1),
    CONSTRAINT emails_thread_check CHECK (held OR thread_id IS NOT NULL),
    UNIQUE (source_id, address_id),
    UNIQUE (org_grn, id),
    FOREIGN KEY (org_grn, thread_id) REFERENCES email_threads (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT emails_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT emails_sealed_check CHECK (
        octet_length(content_sealed) >= 33 AND substring(content_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX emails_of_org ON emails (org_grn, key_version);
CREATE INDEX emails_of_thread ON emails (thread_id, received_at);
CREATE INDEX emails_of_bot_message ON emails (org_grn, bot_grn, message_digest) WHERE message_digest IS NOT NULL;
CREATE INDEX emails_kept_of_org ON emails (org_grn, kept_at);

CREATE TABLE email_attachments (
    email_id        uuid NOT NULL,
    number          integer NOT NULL CHECK (number >= 0),
    org_grn         text NOT NULL,
    size            bigint NOT NULL CHECK (size >= 0),
    file_key_sealed bytea NOT NULL,
    key_version     integer NOT NULL CHECK (key_version >= 1),
    PRIMARY KEY (email_id, number),
    FOREIGN KEY (org_grn, email_id) REFERENCES emails (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT email_attachments_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT email_attachments_sealed_check CHECK (
        octet_length(file_key_sealed) >= 33 AND substring(file_key_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX email_attachments_of_org ON email_attachments (org_grn, key_version);

-- No organization is referenced: its objects are deleted after it.
CREATE TABLE email_object_deletions (
    object   text PRIMARY KEY,
    org_grn  text NOT NULL,
    due_from timestamptz NOT NULL
);
CREATE INDEX email_object_deletions_due ON email_object_deletions (due_from, object);

-- The pieces of an attachment are of 4 MiB each but the last, and an
-- empty one has none.
CREATE FUNCTION email_attachments_list_deletions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO email_object_deletions (object, org_grn, due_from)
    SELECT 'email/' || OLD.email_id || '/' || OLD.number || '/' || n, OLD.org_grn, now()
    FROM generate_series(0, (OLD.size + 4194303) / 4194304 - 1) AS n
    ON CONFLICT (object) DO UPDATE SET due_from = now();
    RETURN NULL;
END $$;

CREATE TRIGGER email_attachments_list_deletions AFTER DELETE ON email_attachments
    FOR EACH ROW EXECUTE FUNCTION email_attachments_list_deletions();

CREATE TABLE email_take_failures (
    source_id    text NOT NULL,
    address_id   uuid NOT NULL,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn      text NOT NULL,
    attempts     integer NOT NULL CHECK (attempts >= 0),
    tried_at     timestamptz NOT NULL,
    set_aside_at timestamptz,
    PRIMARY KEY (source_id, address_id)
);
CREATE INDEX email_take_failures_of_org ON email_take_failures (org_grn, tried_at);
CREATE INDEX email_take_failures_tried ON email_take_failures (tried_at);

ALTER TABLE inbox_rows
    ADD COLUMN thread_id uuid,
    ADD CONSTRAINT inbox_rows_thread_fkey FOREIGN KEY (org_grn, thread_id)
        REFERENCES email_threads (org_grn, id) ON DELETE CASCADE;
ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_of_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_of_check CHECK (
        (kind = 'task' AND of_type IN ('move', 'comment') AND task_id IS NOT NULL AND company IS NULL
         OR kind = 'company' AND of_type = 'company' AND task_id IS NULL AND company IS NOT NULL
         OR kind = 'request' AND of_type = 'call' AND task_id IS NULL AND company IS NULL
         OR kind = 'event' AND of_type = 'connection_notice' AND task_id IS NULL AND company IS NULL
             AND notice IS NOT NULL
         OR kind = 'event' AND of_type = 'event' AND task_id IS NULL AND company IS NULL
             AND notice IS NULL AND subject IS NULL
         OR kind = 'mail' AND of_type IN ('email', 'unread') AND task_id IS NULL AND company IS NULL)
        AND (of_type = 'event') = (service IS NOT NULL)
        AND (of_type = 'event') = (event IS NOT NULL)
        AND (of_type = 'event') = (event_kind IS NOT NULL)
        AND (of_type = 'event') = (locator IS NOT NULL)
        AND (of_type = 'event') = (of_id IS NULL)
        AND (of_type = 'event' OR org_grn IS NOT NULL)
        AND (gone_at IS NULL OR of_type = 'event')
        -- A thread is named by the row of an email and by no other.
        AND (of_type = 'email') = (thread_id IS NOT NULL)) NOT VALID;
ALTER TABLE inbox_rows VALIDATE CONSTRAINT inbox_rows_of_check;
CREATE INDEX inbox_rows_of_thread ON inbox_rows (org_grn, thread_id) WHERE thread_id IS NOT NULL;
CREATE UNIQUE INDEX inbox_rows_of_email ON inbox_rows (owner_grn, org_grn, of_id) WHERE kind = 'mail';
