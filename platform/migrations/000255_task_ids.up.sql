-- The IDs of what is said of a task are its own, and a task's and a
-- comment's are not used again (garam ADR-0475).
--
-- What this changes: task_moves, task_questions, task_answers and
-- task_comments are keyed by the organization, the task and the ID, so
-- that what one task holds refuses and reveals nothing to another.
--
-- What this adds: task_gone and task_gone_comments keep the ID of each
-- deleted task and comment, and nothing else of them. They are written
-- by the deletion itself and read at each making, by triggers. An
-- organization goes with them.
--
-- What this does to stored rows: nothing, no build writes these tables.
SET LOCAL lock_timeout = '5s';

ALTER TABLE task_answers DROP CONSTRAINT task_answers_org_grn_task_id_question_id_fkey;
ALTER TABLE task_answers DROP CONSTRAINT task_answers_pkey, ADD PRIMARY KEY (org_grn, task_id, question_id);
ALTER TABLE task_questions DROP CONSTRAINT task_questions_org_grn_task_id_id_key,
    DROP CONSTRAINT task_questions_pkey, ADD PRIMARY KEY (org_grn, task_id, id);
ALTER TABLE task_answers ADD CONSTRAINT task_answers_org_grn_task_id_question_id_fkey
    FOREIGN KEY (org_grn, task_id, question_id) REFERENCES task_questions (org_grn, task_id, id) ON DELETE CASCADE;
ALTER TABLE task_moves DROP CONSTRAINT task_moves_pkey, ADD PRIMARY KEY (org_grn, task_id, id);
ALTER TABLE task_comments DROP CONSTRAINT task_comments_pkey, ADD PRIMARY KEY (org_grn, task_id, id);

CREATE TABLE task_gone (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id uuid NOT NULL,
    PRIMARY KEY (org_grn, task_id)
);

-- A deleted task's ID is not used again, so its comments' go with it.
CREATE TABLE task_gone_comments (
    org_grn    text NOT NULL,
    task_id    uuid NOT NULL,
    comment_id uuid NOT NULL,
    PRIMARY KEY (org_grn, task_id, comment_id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);

CREATE FUNCTION task_gone_keep() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- Not where the organization itself is going.
    IF EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        INSERT INTO task_gone (org_grn, task_id) VALUES (OLD.org_grn, OLD.id);
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_gone_keep AFTER DELETE ON tasks
    FOR EACH ROW EXECUTE FUNCTION task_gone_keep();

CREATE FUNCTION task_gone_comment_keep() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- Not where the task itself is going.
    IF EXISTS (SELECT 1 FROM tasks WHERE org_grn = OLD.org_grn AND id = OLD.task_id) THEN
        INSERT INTO task_gone_comments (org_grn, task_id, comment_id) VALUES (OLD.org_grn, OLD.task_id, OLD.id);
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_gone_comment_keep AFTER DELETE ON task_comments
    FOR EACH ROW EXECUTE FUNCTION task_gone_comment_keep();

-- Asked after the row is in, so that one waiting on the deletion of the
-- same ID reads what that deletion kept.
CREATE FUNCTION task_gone_refuse() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM task_gone WHERE org_grn = NEW.org_grn AND task_id = NEW.id) THEN
        RAISE unique_violation USING CONSTRAINT = 'task_gone_pkey', MESSAGE = 'a task had this ID';
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_gone_refuse AFTER INSERT ON tasks
    FOR EACH ROW EXECUTE FUNCTION task_gone_refuse();

CREATE FUNCTION task_gone_comment_refuse() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM task_gone_comments
               WHERE org_grn = NEW.org_grn AND task_id = NEW.task_id AND comment_id = NEW.id) THEN
        RAISE unique_violation USING CONSTRAINT = 'task_gone_comments_pkey', MESSAGE = 'a comment had this ID';
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_gone_comment_refuse AFTER INSERT ON task_comments
    FOR EACH ROW EXECUTE FUNCTION task_gone_comment_refuse();
