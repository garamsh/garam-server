-- What sealing the Cowork needs beside the columns 000175 and 000185
-- added (ADR-0356 decisions 7 and 11, ADR-0379). 000185's columns keep
-- their sealed values themselves, by key_version.
--
-- cowork_space_keys keeps an owner's space keys, each wrapped by the
-- root key: an organization's, or a person's for the copies of the
-- personal pages they share. A key goes with its owner. emptied_at is
-- when no row was left under an older version, after which it is
-- deleted.
--
-- A file's media type is read off its title, so it is sealed as the
-- title is; its plaintext column may then hold nothing.
--
-- cowork_page_bytes counts what a row keeps, sealed or not, so four of
-- its triggers read the sealed column where there is one. No row is
-- sealed yet, so no count changes here. 000185's other columns, and the
-- sizes the pages and versions keep themselves, count it already.
--
-- A server from before the sealing must not run beside one that seals
-- (ADR-0379 decision 12). One that does writes plaintext and names no
-- key version, so on a sealed row its write would be kept beside the
-- sealed values, read by nobody and counted by nobody. Each table
-- therefore refuses a row past key version 0 that holds plaintext or
-- lacks a sealed value, and 000185's columns one whose value does not
-- begin with the format and the key version of a sealed one.
--
-- Each partial index holds the rows still in plaintext, which the
-- sealing takes and counts, and is empty once they are sealed.
CREATE TABLE cowork_space_keys (
    org_grn    text REFERENCES orgs (grn) ON DELETE CASCADE,
    user_grn   text REFERENCES users (grn) ON DELETE CASCADE,
    owner_grn  text NOT NULL GENERATED ALWAYS AS (coalesce(org_grn, user_grn)) STORED,
    version    integer NOT NULL CHECK (version >= 1),
    wrapped    text NOT NULL CHECK (wrapped <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    emptied_at timestamptz,
    PRIMARY KEY (owner_grn, version),
    CHECK ((org_grn IS NULL) <> (user_grn IS NULL))
);

CREATE INDEX cowork_space_keys_org_idx ON cowork_space_keys (org_grn) WHERE org_grn IS NOT NULL;
CREATE INDEX cowork_space_keys_user_idx ON cowork_space_keys (user_grn) WHERE user_grn IS NOT NULL;

ALTER TABLE cowork_files
    DROP CONSTRAINT cowork_files_media_type_check,
    ADD CONSTRAINT cowork_files_media_type_check CHECK (char_length(media_type) <= 127),
    ADD COLUMN media_type_sealed bytea;

ALTER TABLE cowork_nodes ADD CONSTRAINT cowork_nodes_sealed_check CHECK (key_version = 0
    OR title = '' AND body = '' AND properties = '{}' AND sheet IS NULL AND links = '{}'
    AND title_sealed IS NOT NULL AND body_sealed IS NOT NULL AND properties_sealed IS NOT NULL AND sheet_sealed IS NOT NULL AND links_sealed IS NOT NULL);
ALTER TABLE cowork_node_versions ADD CONSTRAINT cowork_node_versions_sealed_check CHECK (key_version = 0
    OR title = '' AND body = '' AND properties = '{}' AND sheet IS NULL
    AND title_sealed IS NOT NULL AND body_sealed IS NOT NULL AND properties_sealed IS NOT NULL AND sheet_sealed IS NOT NULL
    AND (name IS NULL OR octet_length(name) >= 33 AND substring(name FOR 5) = '\x01'::bytea || int4send(key_version)));
ALTER TABLE cowork_files ADD CONSTRAINT cowork_files_sealed_check CHECK (key_version = 0
    OR media_type = '' AND data = ''
    AND media_type_sealed IS NOT NULL AND data_sealed IS NOT NULL);
ALTER TABLE cowork_live_states ADD CONSTRAINT cowork_live_states_sealed_check CHECK (key_version = 0
    OR state = ''
    AND state_sealed IS NOT NULL);
ALTER TABLE cowork_live_updates ADD CONSTRAINT cowork_live_updates_sealed_check CHECK (key_version = 0
    OR data = ''
    AND data_sealed IS NOT NULL);
ALTER TABLE cowork_live_checkpoints ADD CONSTRAINT cowork_live_checkpoints_sealed_check CHECK (key_version = 0
    OR octet_length(state) >= 33 AND substring(state FOR 5) = '\x01'::bytea || int4send(key_version));
ALTER TABLE cowork_changes ADD CONSTRAINT cowork_changes_sealed_check CHECK (key_version = 0
    OR (note IS NULL OR octet_length(note) >= 33 AND substring(note FOR 5) = '\x01'::bytea || int4send(key_version))
    AND (was IS NULL OR octet_length(was) >= 33 AND substring(was FOR 5) = '\x01'::bytea || int4send(key_version)));
ALTER TABLE cowork_comments ADD CONSTRAINT cowork_comments_sealed_check CHECK (key_version = 0
    OR body = ''
    AND body_sealed IS NOT NULL);
ALTER TABLE cowork_room_messages ADD CONSTRAINT cowork_room_messages_sealed_check CHECK (key_version = 0
    OR body = ''
    AND body_sealed IS NOT NULL);
ALTER TABLE cowork_runs ADD CONSTRAINT cowork_runs_sealed_check CHECK (key_version = 0
    OR note = ''
    AND note_sealed IS NOT NULL);
ALTER TABLE cowork_wakes ADD CONSTRAINT cowork_wakes_sealed_check CHECK (key_version = 0
    OR who = ''
    AND who_sealed IS NOT NULL);
ALTER TABLE cowork_copies ADD CONSTRAINT cowork_copies_sealed_check CHECK (key_version = 0
    OR name = '' AND body = ''
    AND name_sealed IS NOT NULL AND body_sealed IS NOT NULL);

-- A state is sealed for its revision, so one that moves on without a
-- new state would no longer open.
CREATE FUNCTION cowork_live_states_refuse_unsealed_fold() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the sealed state of page % is of revision %, not %', OLD.node_id, OLD.revision, NEW.revision
        USING ERRCODE = 'check_violation';
END;
$$;

CREATE TRIGGER cowork_live_states_unsealed_fold BEFORE UPDATE ON cowork_live_states
    FOR EACH ROW WHEN (NEW.key_version > 0 AND NEW.revision <> OLD.revision AND NEW.state_sealed IS NOT DISTINCT FROM OLD.state_sealed)
    EXECUTE FUNCTION cowork_live_states_refuse_unsealed_fold();

CREATE INDEX cowork_nodes_unsealed_idx ON cowork_nodes (id) WHERE key_version = 0;
CREATE INDEX cowork_node_versions_unsealed_idx ON cowork_node_versions (node_id, version) WHERE key_version = 0;
CREATE INDEX cowork_files_unsealed_idx ON cowork_files (node_id) WHERE key_version = 0;
CREATE INDEX cowork_live_states_unsealed_idx ON cowork_live_states (node_id) WHERE key_version = 0;
CREATE INDEX cowork_live_updates_unsealed_idx ON cowork_live_updates (node_id, revision) WHERE key_version = 0;
CREATE INDEX cowork_live_checkpoints_unsealed_idx ON cowork_live_checkpoints (node_id, revision) WHERE key_version = 0;
CREATE INDEX cowork_changes_unsealed_idx ON cowork_changes (id) WHERE key_version = 0;
CREATE INDEX cowork_comments_unsealed_idx ON cowork_comments (id) WHERE key_version = 0;
CREATE INDEX cowork_room_messages_unsealed_idx ON cowork_room_messages (id) WHERE key_version = 0;
CREATE INDEX cowork_runs_unsealed_idx ON cowork_runs (id) WHERE key_version = 0;
CREATE INDEX cowork_wakes_unsealed_idx ON cowork_wakes (id) WHERE key_version = 0;
CREATE INDEX cowork_copies_unsealed_idx ON cowork_copies (id) WHERE key_version = 0;

DO $$
DECLARE
    v record;
BEGIN
    FOR v IN SELECT * FROM (VALUES
        ('cowork_room_messages', 'room_id', 'coalesce(octet_length(body_sealed), octet_length(body))'),
        ('cowork_comments',      'node_id', 'coalesce(octet_length(body_sealed), octet_length(body))'),
        ('cowork_live_states',   'node_id', 'coalesce(octet_length(state_sealed), octet_length(state))'),
        ('cowork_live_updates',  'node_id', 'coalesce(octet_length(data_sealed), octet_length(data))')
    ) AS t (tab, page, bytes)
    LOOP
        EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_insert AFTER INSERT ON %I REFERENCING NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', v.tab, v.page, v.bytes);
        EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_update AFTER UPDATE ON %I REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', v.tab, v.page, v.bytes);
        EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_delete AFTER DELETE ON %I REFERENCING OLD TABLE AS old_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', v.tab, v.page, v.bytes);
    END LOOP;
END;
$$;
