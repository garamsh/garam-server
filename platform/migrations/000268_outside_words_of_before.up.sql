-- What was written before garam kept the mark of outside words, and that
-- a mark is never taken back (garam ADR-0475 decision 4).
--
-- What this does to stored rows: what people alone wrote is false, whether
-- they are in the organization still or not. Everything else stays NULL,
-- which is read as true. A row written since the columns came has the mark
-- its writer gave it.
--
-- The rows are filled under a lock that readers pass and writers wait for.
SET LOCAL lock_timeout = '5s';

LOCK TABLE cowork_nodes, cowork_comments, cowork_blobs, registered_bot_mail, bot_seat_mail, team_mail IN SHARE ROW EXCLUSIVE MODE;

-- A page is of people alone where nobody else changed it, wrote it live or
-- wrote into its task.
UPDATE cowork_nodes n SET outside = false
WHERE n.outside IS NULL AND grn_type(n.author_grn) = 'user' AND grn_type(n.editor_grn) = 'user'
  AND NOT EXISTS (SELECT 1 FROM cowork_node_versions v WHERE v.node_id = n.id AND grn_type(v.editor_grn) IS DISTINCT FROM 'user')
  AND NOT EXISTS (SELECT 1 FROM cowork_changes c WHERE c.node_id = n.id AND (c.errand_id IS NOT NULL OR grn_type(c.by_grn) IS DISTINCT FROM 'user'))
  AND NOT EXISTS (SELECT 1 FROM cowork_live_updates u WHERE u.node_id = n.id AND grn_type(u.editor_grn) IS DISTINCT FROM 'user')
  AND NOT EXISTS (SELECT 1 FROM cowork_task_moves m WHERE m.node_id = n.id AND (m.errand_id IS NOT NULL OR grn_type(m.by_grn) IS DISTINCT FROM 'user'))
  AND NOT EXISTS (SELECT 1 FROM cowork_questions q WHERE q.node_id = n.id AND grn_type(q.by_grn) IS DISTINCT FROM 'user')
  AND NOT EXISTS (SELECT 1 FROM cowork_answers a WHERE a.node_id = n.id AND grn_type(a.by_grn) IS DISTINCT FROM 'user')
  AND NOT EXISTS (SELECT 1 FROM cowork_errand_questions q WHERE q.node_id = n.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_errand_answers a WHERE a.node_id = n.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_runs r WHERE r.node_id = n.id);
UPDATE cowork_blobs b SET outside = false FROM cowork_nodes n
WHERE b.outside IS NULL AND b.state = 'finished' AND n.id = b.page_id AND NOT n.outside;
UPDATE cowork_comments SET outside = false WHERE outside IS NULL AND errand_id IS NULL AND grn_type(author_grn) = 'user';
UPDATE registered_bot_mail SET outside = false
WHERE outside IS NULL AND direction = 'in' AND from_bot_grn IS NULL AND grn_type(person_grn) = 'user';
UPDATE bot_seat_mail SET outside = false WHERE outside IS NULL AND from_bot_grn IS NULL AND grn_type(person_grn) = 'user';
UPDATE team_mail SET outside = false WHERE outside IS NULL AND (by_garam OR grn_type(writer_grn) = 'user');

-- words_mark_rises refuses to take a mark back, whoever writes.
CREATE FUNCTION words_mark_rises() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the mark of outside words is not taken back';
END
$$;

CREATE TRIGGER bot_seat_mail_mark_rises BEFORE UPDATE OF outside ON bot_seat_mail
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER cowork_blobs_mark_rises BEFORE UPDATE OF outside ON cowork_blobs
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER cowork_comments_mark_rises BEFORE UPDATE OF outside ON cowork_comments
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER cowork_nodes_mark_rises BEFORE UPDATE OF outside ON cowork_nodes
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER messages_mark_rises BEFORE UPDATE OF outside ON messages
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER registered_bot_mail_mark_rises BEFORE UPDATE OF outside ON registered_bot_mail
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER task_answers_mark_rises BEFORE UPDATE OF outside ON task_answers
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER task_comments_mark_rises BEFORE UPDATE OF outside ON task_comments
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER task_questions_mark_rises BEFORE UPDATE OF outside ON task_questions
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER tasks_mark_rises BEFORE UPDATE OF outside ON tasks
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER team_mail_mark_rises BEFORE UPDATE OF outside ON team_mail
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
