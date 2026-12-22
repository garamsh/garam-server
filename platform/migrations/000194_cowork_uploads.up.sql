-- Files of the Cowork kept as sealed pieces in a store of objects
-- (ADR-0385, garam's ADR-0387).
--
-- cowork_blobs has a row for each file, from the start of its upload:
--   page_id: the page it is of. A new page is made when its upload
--     finishes, so no foreign key holds it.
--   under_id, replaces, over_version: where the upload puts it: a new
--     page under under_id, or page_id over that version, 0 where the
--     sender named none.
--   size: its exact size, counted from the start against what the
--     organization's files may take.
--   file_key, name, media_type: sealed under the page's key, by
--     key_version, as 000185's columns are, and never in plaintext. The
--     name is null for a file sent without one, which its page's title
--     names, and the type until the upload finishes.
-- Its foreign key to cowork_space_keys keeps the version it is sealed
-- under, from a server too that does not know this table. It is NO
-- ACTION, so an organization goes with its files and its keys at once.
--
-- cowork_blob_pieces has a row for each piece the store may hold, written
-- before the object is. writing_until is when no call that stores it can
-- still be under way, and attempt tells one send of it from the next.
--
-- cowork_object_deletions lists the objects to delete from the store.
-- Each is counted until the store has deleted it. An object that was a
-- page's is kept for a while after due_from. It names no foreign key,
-- since an organization's objects outlive it.
--
-- file_id of a page is its file, and of a version the file it had. A
-- version of before this, or by an earlier server, has none, which says
-- that it is not recorded. A page's row in cowork_files, where there is
-- one, is its file before file_id is.
--
-- What this does to stored rows: nothing.
CREATE TABLE cowork_blobs (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_id      uuid NOT NULL,
    under_id     uuid,
    replaces     boolean NOT NULL,
    over_version integer NOT NULL DEFAULT 0 CHECK (over_version >= 0),
    size         bigint NOT NULL CHECK (size >= 0),
    state        text NOT NULL DEFAULT 'uploading' CHECK (state IN ('uploading', 'finished')),
    started_by   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    key_version  integer NOT NULL CHECK (key_version >= 1),
    file_key     bytea NOT NULL,
    name         bytea,
    media_type   bytea,
    CONSTRAINT cowork_blobs_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT cowork_blobs_target_check CHECK (replaces OR over_version = 0),
    CONSTRAINT cowork_blobs_type_check CHECK ((state = 'finished') = (media_type IS NOT NULL)),
    CONSTRAINT cowork_blobs_sealed_check CHECK (
        octet_length(file_key) >= 33 AND substring(file_key FOR 5) = '\x01'::bytea || int4send(key_version)
        AND (name IS NULL OR octet_length(name) >= 33 AND substring(name FOR 5) = '\x01'::bytea || int4send(key_version))
        AND (media_type IS NULL OR octet_length(media_type) >= 33 AND substring(media_type FOR 5) = '\x01'::bytea || int4send(key_version)))
);

CREATE INDEX cowork_blobs_org_idx ON cowork_blobs (org_grn, key_version);
CREATE INDEX cowork_blobs_lapse_idx ON cowork_blobs (expires_at) WHERE state = 'uploading';

CREATE TABLE cowork_blob_pieces (
    blob_id       uuid NOT NULL REFERENCES cowork_blobs (id) ON DELETE CASCADE,
    number        integer NOT NULL CHECK (number >= 0),
    org_grn       text NOT NULL,
    object_id     uuid NOT NULL UNIQUE,
    size          bigint NOT NULL CHECK (size > 0),
    state         text NOT NULL CHECK (state IN ('writing', 'kept', 'finished')),
    attempt       integer NOT NULL DEFAULT 1,
    writing_until timestamptz NOT NULL,
    PRIMARY KEY (blob_id, number)
);

CREATE TABLE cowork_object_deletions (
    object_id uuid PRIMARY KEY,
    org_grn   text NOT NULL,
    size      bigint NOT NULL CHECK (size > 0),
    of_page   boolean NOT NULL,
    due_from  timestamptz NOT NULL
);

CREATE INDEX cowork_object_deletions_org_idx ON cowork_object_deletions (org_grn);
CREATE INDEX cowork_object_deletions_due_idx ON cowork_object_deletions (due_from, object_id);

-- An object whose piece was still being written is due once no call that
-- stores it can end after its deletion.
CREATE FUNCTION cowork_blob_pieces_list_deletions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO cowork_object_deletions (object_id, org_grn, size, of_page, due_from)
    SELECT o.object_id, o.org_grn, o.size, o.state = 'finished',
           CASE WHEN o.state = 'writing' THEN greatest(o.writing_until, clock_timestamp()) ELSE clock_timestamp() END
    FROM old_rows o;
    RETURN NULL;
END;
$$;

CREATE TRIGGER cowork_blob_pieces_deleted AFTER DELETE ON cowork_blob_pieces
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION cowork_blob_pieces_list_deletions();

ALTER TABLE cowork_nodes ADD COLUMN file_id uuid REFERENCES cowork_blobs (id);
ALTER TABLE cowork_node_versions ADD COLUMN file_id uuid REFERENCES cowork_blobs (id);

CREATE INDEX cowork_nodes_file_idx ON cowork_nodes (file_id) WHERE file_id IS NOT NULL;
CREATE INDEX cowork_node_versions_file_idx ON cowork_node_versions (file_id) WHERE file_id IS NOT NULL;

-- A file goes with the last page or version that names it, whichever
-- server or cascade took that away. Its row is locked first, so of two
-- that let go of it at once the later sees what the earlier did.
CREATE FUNCTION cowork_blobs_let_go() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM 1 FROM cowork_blobs b WHERE b.id = OLD.file_id FOR UPDATE;
    DELETE FROM cowork_blobs b
    WHERE b.id = OLD.file_id
      AND NOT EXISTS (SELECT 1 FROM cowork_nodes n WHERE n.file_id = OLD.file_id)
      AND NOT EXISTS (SELECT 1 FROM cowork_node_versions v WHERE v.file_id = OLD.file_id);
    RETURN NULL;
END;
$$;

CREATE TRIGGER cowork_nodes_file_deleted AFTER DELETE ON cowork_nodes
    FOR EACH ROW WHEN (OLD.file_id IS NOT NULL) EXECUTE FUNCTION cowork_blobs_let_go();
CREATE TRIGGER cowork_nodes_file_changed AFTER UPDATE OF file_id ON cowork_nodes
    FOR EACH ROW WHEN (OLD.file_id IS NOT NULL AND NEW.file_id IS DISTINCT FROM OLD.file_id) EXECUTE FUNCTION cowork_blobs_let_go();
CREATE TRIGGER cowork_node_versions_file_deleted AFTER DELETE ON cowork_node_versions
    FOR EACH ROW WHEN (OLD.file_id IS NOT NULL) EXECUTE FUNCTION cowork_blobs_let_go();
CREATE TRIGGER cowork_node_versions_file_changed AFTER UPDATE OF file_id ON cowork_node_versions
    FOR EACH ROW WHEN (OLD.file_id IS NOT NULL AND NEW.file_id IS DISTINCT FROM OLD.file_id) EXECUTE FUNCTION cowork_blobs_let_go();
