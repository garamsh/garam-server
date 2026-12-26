-- What is sealed cannot be read without its columns, so this applies
-- only while no row is: `garam cowork unseal --messages` writes the
-- plaintext back first. The tables are held from before the count, so
-- that no server seals a row once it was counted.
SET LOCAL lock_timeout = '5s';

LOCK TABLE org_messages, org_chat_settings, registered_bot_mail, bot_seat_mail, team_mail, org_mail, messages
    IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    FOREACH t IN ARRAY ARRAY['org_messages', 'org_chat_settings', 'registered_bot_mail', 'bot_seat_mail', 'team_mail', 'org_mail',
                             'messages'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION '% rows of % are sealed; run garam cowork unseal --messages before going back', n, t;
        END IF;
    END LOOP;
END
$$;

DROP TRIGGER space_key_kept_for_messages ON cowork_space_keys;
DROP FUNCTION space_key_kept_for_messages();

CREATE OR REPLACE FUNCTION bot_seat_mail_undelivered() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_body constant text := 'What was written to this seat was not delivered: the seat was deleted while no bot was in it. '
        'Write to somebody else in the organization if it still needs an answer.' || E'\n\nIt began: ';
BEGIN
    IF EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, m.person_grn, 'out', v_body || left(m.body, 200) FROM bot_seat_mail m
        WHERE m.seat_grn = OLD.grn AND m.person_grn IS NOT NULL
        ORDER BY m.created_at;
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, o.user_grn, 'out', 'Your bot "' || b.name || '" wrote to this seat. ' || v_body || left(m.body, 200)
        FROM bot_seat_mail m
            JOIN registered_bots b ON b.grn = m.from_bot_grn AND b.org_grn = OLD.org_grn
            JOIN org_members o ON o.org_grn = b.org_grn AND o.user_grn = b.owner_grn AND o.suspended_at IS NULL
        WHERE m.seat_grn = OLD.grn
        ORDER BY m.created_at;
    END IF;
    RETURN OLD;
END
$$;

CREATE OR REPLACE FUNCTION bot_seat_mail_give() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    WITH taken AS (DELETE FROM bot_seat_mail WHERE seat_grn = NEW.grn RETURNING *)
    INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, created_at)
    SELECT t.id, NEW.bot_grn, t.person_grn, t.from_bot_grn, 'in', t.body, t.created_at FROM taken t;
    RETURN NULL;
END
$$;

DROP INDEX org_messages_unsealed_idx;
DROP INDEX org_chat_settings_unsealed_idx;
DROP INDEX registered_bot_mail_unsealed_idx;
DROP INDEX bot_seat_mail_unsealed_idx;
DROP INDEX team_mail_unsealed_idx;
DROP INDEX org_mail_unsealed_idx;
DROP INDEX messages_unsealed_idx;

ALTER TABLE org_messages
    DROP CONSTRAINT org_messages_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT org_messages_body_check CHECK (octet_length(body) BETWEEN 1 AND 32768);
ALTER TABLE org_chat_settings
    DROP CONSTRAINT org_chat_settings_sealed_check,
    DROP COLUMN name_sealed,
    DROP COLUMN key_version,
    DROP COLUMN id;
ALTER TABLE registered_bot_mail
    DROP CONSTRAINT registered_bot_mail_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT registered_bot_mail_body_check CHECK (char_length(body) BETWEEN 1 AND 65536);
ALTER TABLE bot_seat_mail
    DROP CONSTRAINT bot_seat_mail_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT bot_seat_mail_body_check CHECK (char_length(body) BETWEEN 1 AND 65536);
ALTER TABLE team_mail
    DROP CONSTRAINT team_mail_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT team_mail_body_check CHECK (char_length(body) BETWEEN 1 AND 65536);
ALTER TABLE org_mail
    DROP CONSTRAINT org_mail_sealed_check,
    DROP COLUMN subject_sealed,
    ADD CONSTRAINT org_mail_subject_check CHECK (char_length(subject) BETWEEN 1 AND 200),
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT org_mail_body_check CHECK (octet_length(body) BETWEEN 1 AND 32768);
ALTER TABLE messages
    DROP CONSTRAINT messages_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version;
