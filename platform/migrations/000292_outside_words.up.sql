-- Whether outside words are in what a bot may read (garam ADR-0481
-- decision 17; ADR-0475 decision 4): what somebody of another
-- organization or of none wrote, or what garam cannot tell from that.
--
-- What this adds: the column `outside` of a page, a page's comment, a
-- message, a bot's mail, a team's mail, and a task with its comments,
-- questions and answers. NULL is that it is not known, which is read as
-- true, and is what a row written by an earlier release has.
--
-- Who writes is the setting garam.writer of the transaction: a person's
-- GRN, the ID of a bot's run, or 'kept' for a pass that writes the same
-- words again. The triggers set the column by it and let it only rise.
--
-- And bot_runs.by_person: that the desktop said its owner themselves sent
-- the words of the turn (garam ADR-0481).
--
-- What this does to stored rows: what people of the organization alone
-- wrote is false. Everything else is NULL. No run says it is by a person.
SET LOCAL lock_timeout = '5s';

ALTER TABLE cowork_nodes ADD COLUMN outside boolean;
ALTER TABLE cowork_comments ADD COLUMN outside boolean;
ALTER TABLE messages ADD COLUMN outside boolean;
ALTER TABLE registered_bot_mail ADD COLUMN outside boolean;
ALTER TABLE team_mail ADD COLUMN outside boolean;
ALTER TABLE tasks ADD COLUMN outside boolean;
ALTER TABLE task_comments ADD COLUMN outside boolean;
ALTER TABLE task_questions ADD COLUMN outside boolean;
ALTER TABLE task_answers ADD COLUMN outside boolean;
ALTER TABLE bot_runs ADD COLUMN by_person boolean NOT NULL DEFAULT false;

CREATE FUNCTION is_own_person(p_grn text, p_org text) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM org_members WHERE org_grn = p_org AND user_grn = p_grn AND suspended_at IS NULL)
$$;

-- What was there. A page is of people alone where nobody else changed it,
-- wrote it live or wrote into its task.
UPDATE cowork_nodes n SET outside = false
WHERE is_own_person(n.author_grn, n.org_grn) AND is_own_person(n.editor_grn, n.org_grn)
  AND NOT EXISTS (SELECT 1 FROM cowork_node_versions v WHERE v.node_id = n.id AND NOT is_own_person(v.editor_grn, n.org_grn))
  AND NOT EXISTS (SELECT 1 FROM cowork_changes c WHERE c.node_id = n.id AND (c.errand_id IS NOT NULL OR NOT is_own_person(c.by_grn, n.org_grn)))
  AND NOT EXISTS (SELECT 1 FROM cowork_live_updates u WHERE u.node_id = n.id AND NOT is_own_person(u.editor_grn, n.org_grn))
  AND NOT EXISTS (SELECT 1 FROM cowork_task_moves m WHERE m.node_id = n.id AND (m.errand_id IS NOT NULL OR NOT is_own_person(m.by_grn, n.org_grn)))
  AND NOT EXISTS (SELECT 1 FROM cowork_questions q WHERE q.node_id = n.id AND NOT is_own_person(q.by_grn, n.org_grn))
  AND NOT EXISTS (SELECT 1 FROM cowork_answers a WHERE a.node_id = n.id AND NOT is_own_person(a.by_grn, n.org_grn))
  AND NOT EXISTS (SELECT 1 FROM cowork_errand_questions q WHERE q.node_id = n.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_errand_answers a WHERE a.node_id = n.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_runs r WHERE r.node_id = n.id);
UPDATE cowork_comments c SET outside = false FROM cowork_nodes n
WHERE n.id = c.node_id AND c.errand_id IS NULL AND is_own_person(c.author_grn, n.org_grn);
UPDATE registered_bot_mail m SET outside = false
WHERE m.direction = 'in' AND m.from_bot_grn IS NULL AND is_own_person(m.person_grn, bot_mail_org(m.bot_grn));
UPDATE team_mail m SET outside = false WHERE m.by_garam OR is_own_person(m.writer_grn, m.org_grn);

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

-- words_mark_rises refuses to take a mark back, whoever writes.
CREATE FUNCTION words_mark_rises() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the mark of outside words is not taken back';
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

CREATE TRIGGER cowork_nodes_marked BEFORE INSERT OR UPDATE OF title, body, properties, sheet, title_sealed, body_sealed, properties_sealed, sheet_sealed, file_id ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER cowork_nodes_mark_rises BEFORE UPDATE OF outside ON cowork_nodes
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER cowork_comments_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON cowork_comments
    FOR EACH ROW EXECUTE FUNCTION words_marked('page', 'node_id');
CREATE TRIGGER cowork_comments_mark_rises BEFORE UPDATE OF outside ON cowork_comments
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER messages_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON messages
    FOR EACH ROW EXECUTE FUNCTION words_marked('of', 'recipient_grn');
CREATE TRIGGER messages_mark_rises BEFORE UPDATE OF outside ON messages
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER registered_bot_mail_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON registered_bot_mail
    FOR EACH ROW EXECUTE FUNCTION words_marked('of', 'bot_grn');
CREATE TRIGGER registered_bot_mail_mark_rises BEFORE UPDATE OF outside ON registered_bot_mail
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER team_mail_marked BEFORE INSERT OR UPDATE OF body, body_sealed ON team_mail
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER team_mail_mark_rises BEFORE UPDATE OF outside ON team_mail
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER tasks_marked BEFORE INSERT OR UPDATE OF head, text ON tasks
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER tasks_mark_rises BEFORE UPDATE OF outside ON tasks
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER task_comments_marked BEFORE INSERT OR UPDATE OF said ON task_comments
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER task_comments_mark_rises BEFORE UPDATE OF outside ON task_comments
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER task_questions_marked BEFORE INSERT OR UPDATE OF said ON task_questions
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER task_questions_mark_rises BEFORE UPDATE OF outside ON task_questions
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE TRIGGER task_answers_marked BEFORE INSERT OR UPDATE OF said ON task_answers
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER task_answers_mark_rises BEFORE UPDATE OF outside ON task_answers
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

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
