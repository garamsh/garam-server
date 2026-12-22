-- Takes back 000193, while the store holds nothing: these rows are the
-- only record of what is in it and hold the only keys that open it. A
-- release from before this runs beside the tables, so going back to one
-- does not need this. The tables are held from before the count, so that
-- no upload starts once it was made.
LOCK TABLE cowork_nodes, cowork_node_versions, cowork_blobs, cowork_blob_pieces, cowork_object_deletions IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    files bigint;
    objects bigint;
BEGIN
    SELECT count(*) INTO files FROM cowork_blobs;
    SELECT count(*) INTO objects FROM cowork_object_deletions;
    IF files > 0 OR objects > 0 THEN
        RAISE EXCEPTION '% cowork files are in the store and % objects are to be deleted from it', files, objects;
    END IF;
END
$$;

DROP TRIGGER cowork_nodes_file_deleted ON cowork_nodes;
DROP TRIGGER cowork_nodes_file_changed ON cowork_nodes;
DROP TRIGGER cowork_node_versions_file_deleted ON cowork_node_versions;
DROP TRIGGER cowork_node_versions_file_changed ON cowork_node_versions;
DROP FUNCTION cowork_blobs_let_go();

ALTER TABLE cowork_nodes DROP COLUMN file_id;
ALTER TABLE cowork_node_versions DROP COLUMN file_id;

DROP TABLE cowork_object_deletions;
DROP TABLE cowork_blob_pieces;
DROP FUNCTION cowork_blob_pieces_list_deletions();
DROP TABLE cowork_blobs;
