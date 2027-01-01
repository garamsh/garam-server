-- Whether outside words are in what a bot may read (garam ADR-0481
-- decision 17; ADR-0475 decision 4): what somebody of another
-- organization or of none wrote, or what garam cannot tell from that.
--
-- What this adds: the column `outside` of a page, a page's comment, a
-- file or an upload, a message, a bot's mail, the mail of a seat that no
-- bot is in, a team's mail, and a task with its comments, questions and
-- answers. NULL is that it is not known, which is read as true, and is
-- what a row written by an earlier release has.
--
-- Who writes is the setting garam.writer of the transaction: a person's
-- GRN, the ID of a bot's run, 'garam' for words of garam's own, or 'kept'
-- for a pass that writes the same words again. The triggers set the column by it and let it only rise.
--
-- And bot_runs.by_person: that the desktop said its owner themselves sent
-- the words of the turn (garam ADR-0481).
--
-- What this does to stored rows: nothing. The next migration fills them,
-- so that no table is held against its readers meanwhile.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_nodes ADD COLUMN outside boolean;
ALTER TABLE cowork_comments ADD COLUMN outside boolean;
ALTER TABLE cowork_blobs ADD COLUMN outside boolean;
ALTER TABLE messages ADD COLUMN outside boolean;
ALTER TABLE registered_bot_mail ADD COLUMN outside boolean;
ALTER TABLE bot_seat_mail ADD COLUMN outside boolean;
ALTER TABLE team_mail ADD COLUMN outside boolean;
ALTER TABLE tasks ADD COLUMN outside boolean;
ALTER TABLE task_comments ADD COLUMN outside boolean;
ALTER TABLE task_questions ADD COLUMN outside boolean;
ALTER TABLE task_answers ADD COLUMN outside boolean;
ALTER TABLE bot_runs ADD COLUMN by_person boolean NOT NULL DEFAULT false;

CREATE FUNCTION is_own_person(p_grn text, p_org text) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM org_members WHERE org_grn = p_org AND user_grn = p_grn AND suspended_at IS NULL)
$$;

-- words_mark is what a write into the organization bears, by who writes
-- in this transaction. A run's row is locked, so its mark does not rise
-- between the reading and the commit.
CREATE FUNCTION words_mark(p_org text) RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    v_writer text := coalesce(current_setting('garam.writer', true), '');
    v_mark   boolean;
BEGIN
    IF v_writer = '' THEN
        RETURN NULL;
    END IF;
    IF v_writer = 'garam' THEN
        RETURN false;
    END IF;
    IF starts_with(v_writer, 'grn:') THEN
        RETURN CASE WHEN is_own_person(v_writer, p_org) THEN false END;
    END IF;
    SELECT r.outside INTO v_mark FROM bot_runs r
    WHERE r.id = v_writer::uuid AND r.org_grn = p_org AND r.ended_at IS NULL FOR SHARE;
    RETURN v_mark;
END
$$;

-- words_marked sets the mark of a row whose words are written. Its
-- arguments are where the row's organization is found: the column that
-- holds it, or `of`, the column with a GRN of the organization's, or
-- `page`, the column with the page the row is of.
CREATE FUNCTION words_marked() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_org  text;
    v_mark boolean;
BEGIN
    IF current_setting('garam.writer', true) = 'kept' THEN
        IF TG_OP = 'UPDATE' THEN
            NEW.outside := OLD.outside;
        END IF;
        RETURN NEW;
    END IF;
    CASE TG_ARGV[0]
        WHEN 'of' THEN
            v_org := 'grn:root/iam/org/' || grn_org(to_jsonb(NEW) ->> TG_ARGV[1]);
        WHEN 'page' THEN
            SELECT n.org_grn INTO v_org FROM cowork_nodes n WHERE n.id = (to_jsonb(NEW) ->> TG_ARGV[1])::uuid;
        ELSE
            v_org := to_jsonb(NEW) ->> TG_ARGV[0];
    END CASE;
    v_mark := words_mark(v_org);
    IF TG_OP = 'INSERT' THEN
        NEW.outside := CASE WHEN NEW.outside THEN true ELSE v_mark END;
    ELSIF OLD.outside OR v_mark THEN
        NEW.outside := true;
    ELSIF OLD.outside IS NULL OR v_mark IS NULL THEN
        NEW.outside := NULL;
    END IF;
    RETURN NEW;
END
$$;

-- page_marked raises a page's mark for what is written into the page
-- beside its own row.
CREATE FUNCTION page_marked() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_org  text;
    v_was  boolean;
    v_mark boolean;
BEGIN
    IF current_setting('garam.writer', true) = 'kept' THEN
        RETURN NULL;
    END IF;
    SELECT n.org_grn, n.outside INTO v_org, v_was FROM cowork_nodes n WHERE n.id = NEW.node_id;
    IF v_was THEN
        RETURN NULL;
    END IF;
    v_mark := words_mark(v_org);
    IF v_mark OR (v_mark IS NULL AND v_was IS NOT NULL) THEN
        UPDATE cowork_nodes SET outside = v_mark WHERE id = NEW.node_id;
    END IF;
    RETURN NULL;
END
$$;

-- blob_marked raises an upload's mark for each part of it that is sent.
CREATE FUNCTION blob_marked() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_mark boolean;
BEGIN
    IF current_setting('garam.writer', true) = 'kept' THEN
        RETURN NULL;
    END IF;
    v_mark := words_mark(NEW.org_grn);
    UPDATE cowork_blobs SET outside = v_mark
    WHERE id = NEW.blob_id AND outside IS NOT TRUE AND (v_mark OR (v_mark IS NULL AND outside IS NOT NULL));
    RETURN NULL;
END
$$;

-- file_marks_page raises the mark of a page to that of the file it is
-- given: a new one, or one of a version that is taken back. It runs after
-- words_marked, by its name.
CREATE FUNCTION file_marks_page() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_mark boolean;
BEGIN
    IF NEW.file_id IS NULL OR NEW.outside OR current_setting('garam.writer', true) = 'kept' THEN
        RETURN NEW;
    END IF;
    SELECT b.outside INTO v_mark FROM cowork_blobs b WHERE b.id = NEW.file_id;
    IF v_mark IS DISTINCT FROM false THEN
        NEW.outside := v_mark;
    END IF;
    RETURN NEW;
END
$$;

-- What waited for a seat is given to the bot that comes into it with its
-- marks, whoever put the bot there.
CREATE OR REPLACE FUNCTION bot_seat_mail_give() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_writer text := coalesce(current_setting('garam.writer', true), '');
BEGIN
    PERFORM set_config('garam.writer', 'kept', true);
    WITH taken AS (DELETE FROM bot_seat_mail WHERE seat_grn = NEW.grn RETURNING *)
    INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, body_sealed, key_version, created_at, outside)
    SELECT t.id, NEW.bot_grn, t.person_grn, t.from_bot_grn, 'in', t.body, t.body_sealed, t.key_version, t.created_at, t.outside FROM taken t;
    PERFORM set_config('garam.writer', v_writer, true);
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_nodes_marked BEFORE INSERT OR UPDATE OF title, body, properties, sheet, title_sealed, body_sealed, properties_sealed, sheet_sealed, file_id ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER cowork_nodes_marked_by_file BEFORE INSERT OR UPDATE OF file_id ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION file_marks_page();

CREATE TRIGGER cowork_blobs_marked BEFORE INSERT OR UPDATE OF name ON cowork_blobs
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER cowork_blob_pieces_mark_blob AFTER INSERT OR UPDATE OF attempt ON cowork_blob_pieces
    FOR EACH ROW EXECUTE FUNCTION blob_marked();

CREATE TRIGGER cowork_comments_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON cowork_comments
    FOR EACH ROW EXECUTE FUNCTION words_marked('page', 'node_id');

CREATE TRIGGER messages_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON messages
    FOR EACH ROW EXECUTE FUNCTION words_marked('of', 'recipient_grn');

CREATE TRIGGER registered_bot_mail_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON registered_bot_mail
    FOR EACH ROW EXECUTE FUNCTION words_marked('of', 'bot_grn');

CREATE TRIGGER bot_seat_mail_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON bot_seat_mail
    FOR EACH ROW EXECUTE FUNCTION words_marked('of', 'seat_grn');

CREATE TRIGGER team_mail_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON team_mail
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER tasks_marked BEFORE INSERT OR UPDATE OF head, text ON tasks
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER task_comments_marked BEFORE INSERT OR UPDATE OF said ON task_comments
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER task_questions_marked BEFORE INSERT OR UPDATE OF said ON task_questions
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER task_answers_marked BEFORE INSERT OR UPDATE OF said ON task_answers
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');

CREATE TRIGGER cowork_live_updates_mark_page AFTER INSERT ON cowork_live_updates
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_changes_mark_page AFTER INSERT ON cowork_changes
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_task_moves_mark_page AFTER INSERT OR UPDATE OF said ON cowork_task_moves
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_questions_mark_page AFTER INSERT OR UPDATE OF said ON cowork_questions
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_answers_mark_page AFTER INSERT OR UPDATE OF said ON cowork_answers
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_errand_questions_mark_page AFTER INSERT ON cowork_errand_questions
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_errand_answers_mark_page AFTER INSERT ON cowork_errand_answers
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_runs_mark_page AFTER INSERT ON cowork_runs
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_files_mark_page AFTER INSERT OR UPDATE OF data, data_sealed, media_type_sealed ON cowork_files
    FOR EACH ROW EXECUTE FUNCTION page_marked();

CREATE TRIGGER cowork_node_versions_mark_page AFTER UPDATE OF name ON cowork_node_versions
    FOR EACH ROW EXECUTE FUNCTION page_marked();
