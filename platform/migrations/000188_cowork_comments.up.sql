-- Comments as conversations held to a page's words (garam ADR-0379,
-- ADR-0383).
--
-- cowork_comments:
--   thread_id: the conversation a comment is in, by its first comment,
--     which names itself.
--   resolved_by, resolved_at, deleted: of a first comment alone. A
--     deleted one stays, empty, while it has replies.
--   place: the words a first comment is on and where they stand, sealed
--     as its body is. It keeps its plaintext and its sealed value itself,
--     by key_version, as 000185's columns do.
-- comments_revision, of a page and of a copy, moves with every change to
-- what is said there.
--
-- What this does to stored rows: each comment becomes the first of a
-- conversation of its own about the page. No body and no size changes.
--
-- A server from before this names no conversation, so its comments are
-- refused while it runs beside one after it, and nothing else of it is.
ALTER TABLE cowork_comments
    ADD COLUMN thread_id   uuid,
    ADD COLUMN resolved_by text,
    ADD COLUMN resolved_at timestamptz,
    ADD COLUMN edited_at   timestamptz,
    ADD COLUMN deleted     boolean NOT NULL DEFAULT false,
    ADD COLUMN place       bytea;

UPDATE cowork_comments SET thread_id = id;

ALTER TABLE cowork_comments
    ALTER COLUMN thread_id SET NOT NULL,
    ADD CONSTRAINT cowork_comments_thread_fkey FOREIGN KEY (thread_id) REFERENCES cowork_comments (id) ON DELETE CASCADE,
    ADD CONSTRAINT cowork_comments_resolved_check CHECK ((resolved_by IS NULL) = (resolved_at IS NULL)),
    ADD CONSTRAINT cowork_comments_first_check CHECK (thread_id = id
        OR resolved_at IS NULL AND NOT deleted AND place IS NULL),
    DROP CONSTRAINT cowork_comments_sealed_check,
    ADD CONSTRAINT cowork_comments_sealed_check CHECK (key_version = 0
        OR body = ''
        AND body_sealed IS NOT NULL
        AND (place IS NULL OR octet_length(place) >= 33 AND substring(place FOR 5) = '\x01'::bytea || int4send(key_version)));

CREATE INDEX cowork_comments_thread_idx ON cowork_comments (thread_id, seq);
CREATE INDEX cowork_comments_open_node_idx ON cowork_comments (node_id) WHERE thread_id = id AND resolved_at IS NULL AND node_id IS NOT NULL;
CREATE INDEX cowork_comments_open_copy_idx ON cowork_comments (copy_id) WHERE thread_id = id AND resolved_at IS NULL AND copy_id IS NOT NULL;

ALTER TABLE cowork_nodes ADD COLUMN comments_revision bigint NOT NULL DEFAULT 0 CHECK (comments_revision >= 0);
ALTER TABLE cowork_copies ADD COLUMN comments_revision bigint NOT NULL DEFAULT 0 CHECK (comments_revision >= 0);

DO $$
DECLARE
    bytes text := 'coalesce(octet_length(body_sealed), octet_length(body)) + coalesce(octet_length(place), 0)';
BEGIN
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_insert AFTER INSERT ON cowork_comments REFERENCING NEW TABLE AS new_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_update AFTER UPDATE ON cowork_comments REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_delete AFTER DELETE ON cowork_comments REFERENCING OLD TABLE AS old_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
END;
$$;
