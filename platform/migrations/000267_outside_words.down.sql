-- Back to rows that do not say whether outside words are in them.
--
-- Down and up again loses the marks: the fill of the next migration knows
-- a row by who wrote it alone, so what a person made from marked words, as
-- a page of a marked template, is clean after it.
SET LOCAL lock_timeout = '5s';

DROP TRIGGER cowork_live_updates_mark_page ON cowork_live_updates;
DROP TRIGGER cowork_changes_mark_page ON cowork_changes;
DROP TRIGGER cowork_task_moves_mark_page ON cowork_task_moves;
DROP TRIGGER cowork_questions_mark_page ON cowork_questions;
DROP TRIGGER cowork_answers_mark_page ON cowork_answers;
DROP TRIGGER cowork_errand_questions_mark_page ON cowork_errand_questions;
DROP TRIGGER cowork_errand_answers_mark_page ON cowork_errand_answers;
DROP TRIGGER cowork_runs_mark_page ON cowork_runs;
DROP TRIGGER cowork_files_mark_page ON cowork_files;
DROP TRIGGER cowork_node_versions_mark_page ON cowork_node_versions;
DROP TRIGGER cowork_blob_pieces_mark_blob ON cowork_blob_pieces;
DROP TRIGGER cowork_blobs_marked ON cowork_blobs;
DROP TRIGGER cowork_nodes_marked_by_file ON cowork_nodes;
DROP TRIGGER cowork_nodes_marked ON cowork_nodes;
DROP TRIGGER cowork_comments_marked ON cowork_comments;
DROP TRIGGER messages_marked ON messages;
DROP TRIGGER registered_bot_mail_marked ON registered_bot_mail;
DROP TRIGGER bot_seat_mail_marked ON bot_seat_mail;
DROP TRIGGER team_mail_marked ON team_mail;
DROP TRIGGER tasks_marked ON tasks;
DROP TRIGGER task_comments_marked ON task_comments;
DROP TRIGGER task_questions_marked ON task_questions;
DROP TRIGGER task_answers_marked ON task_answers;
CREATE OR REPLACE FUNCTION bot_seat_mail_give() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    WITH taken AS (DELETE FROM bot_seat_mail WHERE seat_grn = NEW.grn RETURNING *)
    INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, body_sealed, key_version, created_at)
    SELECT t.id, NEW.bot_grn, t.person_grn, t.from_bot_grn, 'in', t.body, t.body_sealed, t.key_version, t.created_at FROM taken t;
    RETURN NULL;
END
$$;
DROP FUNCTION file_marks_page();
DROP FUNCTION blob_marked();
DROP FUNCTION page_marked();
DROP FUNCTION words_marked();
DROP FUNCTION words_mark(text);
ALTER TABLE bot_runs DROP COLUMN by_person;
ALTER TABLE cowork_nodes DROP COLUMN outside;
ALTER TABLE cowork_comments DROP COLUMN outside;
ALTER TABLE cowork_blobs DROP COLUMN outside;
ALTER TABLE messages DROP COLUMN outside;
ALTER TABLE registered_bot_mail DROP COLUMN outside;
ALTER TABLE bot_seat_mail DROP COLUMN outside;
ALTER TABLE team_mail DROP COLUMN outside;
ALTER TABLE tasks DROP COLUMN outside;
ALTER TABLE task_comments DROP COLUMN outside;
ALTER TABLE task_questions DROP COLUMN outside;
ALTER TABLE task_answers DROP COLUMN outside;
DROP FUNCTION is_own_person(text, text);
