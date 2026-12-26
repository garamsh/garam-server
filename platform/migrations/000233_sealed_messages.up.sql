-- A message is kept sealed under its organization's space key: the
-- sealed text and the version of the key it is under, beside the column
-- of its plaintext. A row holds one of the two, and its key version
-- says which: 0 is plaintext. Where it is sealed the plaintext column
-- is empty, and the sealed one begins with the format and that version.
-- Sealing makes a text 33 bytes longer.
--
-- What this does to stored rows: each keeps its text and is at version
-- 0, and org_chat_settings is written again with an identifier in each.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_messages
    DROP CONSTRAINT org_messages_body_check,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT org_messages_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL AND octet_length(body) BETWEEN 1 AND 32768
        OR key_version > 0 AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX org_messages_unsealed_idx ON org_messages (id) WHERE key_version = 0;

-- The identifier is what the key of a chat's name is derived for.
ALTER TABLE org_chat_settings
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid() CONSTRAINT org_chat_settings_id_key UNIQUE,
    ADD COLUMN name_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT org_chat_settings_sealed_check CHECK (
        key_version = 0 AND name_sealed IS NULL
        OR key_version > 0 AND name = '' AND name_sealed IS NOT NULL AND octet_length(name_sealed) >= 33
            AND substring(name_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX org_chat_settings_unsealed_idx ON org_chat_settings (id) WHERE key_version = 0;

ALTER TABLE registered_bot_mail
    DROP CONSTRAINT registered_bot_mail_body_check,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT registered_bot_mail_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL AND char_length(body) BETWEEN 1 AND 65536
        OR key_version > 0 AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX registered_bot_mail_unsealed_idx ON registered_bot_mail (id) WHERE key_version = 0;

ALTER TABLE bot_seat_mail
    DROP CONSTRAINT bot_seat_mail_body_check,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT bot_seat_mail_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL AND char_length(body) BETWEEN 1 AND 65536
        OR key_version > 0 AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX bot_seat_mail_unsealed_idx ON bot_seat_mail (id) WHERE key_version = 0;

ALTER TABLE team_mail
    DROP CONSTRAINT team_mail_body_check,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT team_mail_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL AND char_length(body) BETWEEN 1 AND 65536
        OR key_version > 0 AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX team_mail_unsealed_idx ON team_mail (id) WHERE key_version = 0;

ALTER TABLE org_mail
    DROP CONSTRAINT org_mail_subject_check,
    DROP CONSTRAINT org_mail_body_check,
    ADD COLUMN subject_sealed bytea,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT org_mail_sealed_check CHECK (
        key_version = 0 AND subject_sealed IS NULL AND body_sealed IS NULL
            AND char_length(subject) BETWEEN 1 AND 200 AND octet_length(body) BETWEEN 1 AND 32768
        OR key_version > 0 AND subject = '' AND body = ''
            AND subject_sealed IS NOT NULL AND octet_length(subject_sealed) >= 34
            AND substring(subject_sealed FOR 5) = '\x01'::bytea || int4send(key_version)
            AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX org_mail_unsealed_idx ON org_mail (id) WHERE key_version = 0;

-- A completed message holds no body and is at version 0.
ALTER TABLE messages
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT messages_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL
        OR key_version > 0 AND body IS NOT NULL AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 33
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version));
CREATE INDEX messages_unsealed_idx ON messages (id) WHERE key_version = 0 AND completed_at IS NULL;

-- A piece keeps its identifier and its organization as it goes from the
-- seat to its bot, so what it is sealed for stays the same.
CREATE OR REPLACE FUNCTION bot_seat_mail_give() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    WITH taken AS (DELETE FROM bot_seat_mail WHERE seat_grn = NEW.grn RETURNING *)
    INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, body_sealed, key_version, created_at)
    SELECT t.id, NEW.bot_grn, t.person_grn, t.from_bot_grn, 'in', t.body, t.body_sealed, t.key_version, t.created_at FROM taken t;
    RETURN NULL;
END
$$;

-- The database opens no sealed text, so the notice of a sealed piece
-- says nothing of how it began.
CREATE OR REPLACE FUNCTION bot_seat_mail_undelivered() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_body constant text := 'What was written to this seat was not delivered: the seat was deleted while no bot was in it. '
        'Write to somebody else in the organization if it still needs an answer.';
BEGIN
    IF EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, m.person_grn, 'out', v_body || CASE m.key_version WHEN 0 THEN E'\n\nIt began: ' || left(m.body, 200) ELSE '' END
        FROM bot_seat_mail m
        WHERE m.seat_grn = OLD.grn AND m.person_grn IS NOT NULL
        ORDER BY m.created_at;
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, o.user_grn, 'out', 'Your bot "' || b.name || '" wrote to this seat. ' || v_body
            || CASE m.key_version WHEN 0 THEN E'\n\nIt began: ' || left(m.body, 200) ELSE '' END
        FROM bot_seat_mail m
            JOIN registered_bots b ON b.grn = m.from_bot_grn AND b.org_grn = OLD.org_grn
            JOIN org_members o ON o.org_grn = b.org_grn AND o.user_grn = b.owner_grn AND o.suspended_at IS NULL
        WHERE m.seat_grn = OLD.grn
        ORDER BY m.created_at;
    END IF;
    RETURN OLD;
END
$$;

-- A version of an organization's key stays while a message is under it,
-- whoever deletes it: a release that does not know these columns finds
-- the version without a row. It goes with its organization.
CREATE FUNCTION space_key_kept_for_messages() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.org_grn IS NULL OR NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        RETURN OLD;
    END IF;
    IF EXISTS (SELECT 1 FROM org_messages WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM org_chat_settings WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM org_mail WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM team_mail WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM registered_bot_mail WHERE key_version = OLD.version AND grn_org(bot_grn) = grn_id(OLD.org_grn))
        OR EXISTS (SELECT 1 FROM bot_seat_mail WHERE key_version = OLD.version AND grn_org(seat_grn) = grn_id(OLD.org_grn))
        OR EXISTS (SELECT 1 FROM messages WHERE key_version = OLD.version AND grn_org(recipient_grn) = grn_id(OLD.org_grn))
    THEN
        RETURN NULL;
    END IF;
    RETURN OLD;
END
$$;
CREATE TRIGGER space_key_kept_for_messages BEFORE DELETE ON cowork_space_keys
    FOR EACH ROW EXECUTE FUNCTION space_key_kept_for_messages();
