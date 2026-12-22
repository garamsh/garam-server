-- Takes back 000188. The conversations go and what was said stays, each
-- comment one of the page's flat list again. A deleted first comment
-- goes, as nothing is left of it, and so do the places and who resolved
-- what.
--
-- It stops while a comment is sealed, as 000186's down does: a place is
-- under its comment's key version, which the server before this would
-- not know to bring to a new key.
LOCK TABLE cowork_nodes, cowork_copies, cowork_comments, cowork_page_bytes IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM cowork_comments WHERE key_version > 0;
    IF n > 0 THEN
        RAISE EXCEPTION '% comments are sealed; run garam cowork unseal before going back', n;
    END IF;
END
$$;

ALTER TABLE cowork_comments DROP CONSTRAINT cowork_comments_thread_fkey;

-- While the triggers still count a place.
DELETE FROM cowork_comments WHERE deleted;
UPDATE cowork_comments SET place = NULL WHERE place IS NOT NULL;
UPDATE cowork_copies c
SET size = coalesce(octet_length(c.name_sealed), octet_length(c.name)) + coalesce(octet_length(c.body_sealed), octet_length(c.body))
         + coalesce((SELECT sum(octet_length(k.body)) FROM cowork_comments k WHERE k.copy_id = c.id), 0);

DO $$
DECLARE
    bytes text := 'coalesce(octet_length(body_sealed), octet_length(body))';
BEGIN
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_insert AFTER INSERT ON cowork_comments REFERENCING NEW TABLE AS new_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_update AFTER UPDATE ON cowork_comments REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
    EXECUTE format('CREATE OR REPLACE TRIGGER cowork_page_bytes_delete AFTER DELETE ON cowork_comments REFERENCING OLD TABLE AS old_rows
        FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(%L, %L)', 'node_id', bytes);
END;
$$;

ALTER TABLE cowork_nodes DROP COLUMN comments_revision;
ALTER TABLE cowork_copies DROP COLUMN comments_revision;

DROP INDEX cowork_comments_thread_idx;
DROP INDEX cowork_comments_open_node_idx;
DROP INDEX cowork_comments_open_copy_idx;

ALTER TABLE cowork_comments
    DROP CONSTRAINT cowork_comments_first_check,
    DROP CONSTRAINT cowork_comments_resolved_check,
    DROP CONSTRAINT cowork_comments_sealed_check,
    ADD CONSTRAINT cowork_comments_sealed_check CHECK (key_version = 0
        OR body = ''
        AND body_sealed IS NOT NULL),
    DROP COLUMN thread_id,
    DROP COLUMN resolved_by,
    DROP COLUMN resolved_at,
    DROP COLUMN edited_at,
    DROP COLUMN deleted,
    DROP COLUMN place;
