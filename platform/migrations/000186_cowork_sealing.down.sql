-- The space keys go, so this applies only while no row is sealed under
-- them: `garam cowork unseal` writes the plaintext back first (ADR-0356
-- decision 11). The tables are held from before the count, so that no
-- server seals a row once it was counted.
LOCK TABLE cowork_nodes, cowork_node_versions, cowork_files, cowork_live_states, cowork_live_updates, cowork_live_checkpoints,
    cowork_changes, cowork_comments, cowork_room_messages, cowork_copies, cowork_wakes, cowork_runs, cowork_space_keys
    IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    FOREACH t IN ARRAY ARRAY['cowork_nodes', 'cowork_node_versions', 'cowork_files', 'cowork_live_states',
                             'cowork_live_updates', 'cowork_live_checkpoints', 'cowork_changes', 'cowork_comments', 'cowork_room_messages',
                             'cowork_copies', 'cowork_wakes', 'cowork_runs'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION '% rows of % are sealed; run garam cowork unseal before going back', n, t;
        END IF;
    END LOOP;
END
$$;

DROP TRIGGER cowork_live_states_unsealed_fold ON cowork_live_states;
DROP FUNCTION cowork_live_states_refuse_unsealed_fold();

ALTER TABLE cowork_nodes DROP CONSTRAINT cowork_nodes_sealed_check;
ALTER TABLE cowork_node_versions DROP CONSTRAINT cowork_node_versions_sealed_check;
ALTER TABLE cowork_files DROP CONSTRAINT cowork_files_sealed_check;
ALTER TABLE cowork_live_states DROP CONSTRAINT cowork_live_states_sealed_check;
ALTER TABLE cowork_live_updates DROP CONSTRAINT cowork_live_updates_sealed_check;
ALTER TABLE cowork_live_checkpoints DROP CONSTRAINT cowork_live_checkpoints_sealed_check;
ALTER TABLE cowork_changes DROP CONSTRAINT cowork_changes_sealed_check;
ALTER TABLE cowork_comments DROP CONSTRAINT cowork_comments_sealed_check;
ALTER TABLE cowork_room_messages DROP CONSTRAINT cowork_room_messages_sealed_check;
ALTER TABLE cowork_runs DROP CONSTRAINT cowork_runs_sealed_check;
ALTER TABLE cowork_wakes DROP CONSTRAINT cowork_wakes_sealed_check;
ALTER TABLE cowork_copies DROP CONSTRAINT cowork_copies_sealed_check;

DROP INDEX cowork_nodes_unsealed_idx;
DROP INDEX cowork_node_versions_unsealed_idx;
DROP INDEX cowork_files_unsealed_idx;
DROP INDEX cowork_live_states_unsealed_idx;
DROP INDEX cowork_live_updates_unsealed_idx;
DROP INDEX cowork_live_checkpoints_unsealed_idx;
DROP INDEX cowork_changes_unsealed_idx;
DROP INDEX cowork_comments_unsealed_idx;
DROP INDEX cowork_room_messages_unsealed_idx;
DROP INDEX cowork_runs_unsealed_idx;
DROP INDEX cowork_wakes_unsealed_idx;
DROP INDEX cowork_copies_unsealed_idx;

ALTER TABLE cowork_files
    DROP CONSTRAINT cowork_files_media_type_check,
    ADD CONSTRAINT cowork_files_media_type_check CHECK (char_length(media_type) BETWEEN 1 AND 127),
    DROP COLUMN media_type_sealed;

DO $$
DECLARE
    v record;
BEGIN
    FOR v IN SELECT * FROM (VALUES
        ('cowork_room_messages', 'room_id', 'octet_length(body)'),
        ('cowork_comments',      'node_id', 'octet_length(body)'),
        ('cowork_live_states',   'node_id', 'octet_length(state)'),
        ('cowork_live_updates',  'node_id', 'octet_length(data)')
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

DROP TABLE cowork_space_keys;
