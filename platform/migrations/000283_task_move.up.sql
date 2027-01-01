-- The move of an organization's tasks out of Cowork's tables (garam
-- ADR-0475; garam-server ADR-0467 decisions 17 and 18).
--
-- What this adds:
--   task_held: a moved task nobody may see yet, that of a page in the
--       trash or one nobody may read. It has no task_people row, so no
--       route answers it.
--   task_move_unopened: a page that did not open, which gave no task.
--   task_move_forbidden: an organization the move leaves for its rules
--       that forbid documents on more than a page, by their names, and
--       whether an operator passed it (ADR-0494).
--   cowork_task_page_changes: a page of a moved organization whose
--       values or place in the trash no longer say what its old rows of
--       tasks do, which `garam tasks back` counts.
--   task_old_rows_frozen: once an organization's tasks are moved, its
--       old rows of tasks take no new row and no change, but what has
--       to go on until they are dropped (ADR-0467 decision 19): a
--       deletion, a resealing, the names an erasing takes out and the
--       state of an errand that something ended.
--
-- What this does to stored rows: nothing, the tables are new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE task_held (
    org_grn text NOT NULL,
    task_id uuid NOT NULL,
    PRIMARY KEY (org_grn, task_id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);

CREATE TABLE task_move_unopened (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_id uuid NOT NULL,
    PRIMARY KEY (org_grn, page_id)
);

CREATE TABLE task_move_forbidden (
    org_grn text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    rules text[] NOT NULL DEFAULT '{}',
    passed_at timestamptz
);

CREATE TABLE cowork_task_page_changes (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    page_id uuid NOT NULL,
    PRIMARY KEY (org_grn, page_id)
);

CREATE FUNCTION task_old_rows_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb := to_jsonb(NEW);
    v_let text[] := '{}';
    v_moved boolean;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF current_setting('garam.resealing', true) = 'on' THEN
            v_let := ARRAY['said', 'key_version'];
        ELSIF TG_TABLE_NAME = 'cowork_errands' THEN
            v_let := ARRAY['bot_name', 'bot_look', 'state', 'since', 'over_why',
                'stopped_why', 'heard_at', 'gone_at', 'left_at', 'runs',
                'session_id', 'run_key', 'conversation', 'fresh', 'start_over'];
        END IF;
        IF v_row - v_let = to_jsonb(OLD) - v_let THEN
            RETURN NEW;
        END IF;
    ELSIF TG_TABLE_NAME = 'cowork_errand_events' THEN
        -- The record of a state an errand above went to.
        RETURN NEW;
    END IF;

    IF v_row ? 'org_grn' THEN
        SELECT moved_at IS NOT NULL INTO v_moved
        FROM task_moving WHERE org_grn = v_row ->> 'org_grn';
    ELSIF v_row ->> 'node_id' IS NOT NULL THEN
        SELECT m.moved_at IS NOT NULL INTO v_moved
        FROM cowork_nodes n JOIN task_moving m ON m.org_grn = n.org_grn
        WHERE n.id = (v_row ->> 'node_id')::uuid;
    ELSE
        -- A notice of no organization moves by itself.
        SELECT moved_at IS NOT NULL INTO v_moved FROM notice_moving;
    END IF;
    IF v_moved THEN
        RAISE EXCEPTION '% keeps what it held when tasks moved', TG_TABLE_NAME
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    RETURN NEW;
END
$$;

DO $$
DECLARE
    v_table text;
BEGIN
    FOREACH v_table IN ARRAY ARRAY['cowork_tasks', 'cowork_task_people',
        'cowork_task_moves', 'cowork_task_laters', 'cowork_tasks_unread',
        'cowork_questions', 'cowork_answers', 'cowork_notices',
        'cowork_errands', 'cowork_errand_events', 'cowork_errand_questions',
        'cowork_errand_answers']
    LOOP
        EXECUTE format('CREATE TRIGGER task_old_rows_frozen BEFORE INSERT OR UPDATE ON %I '
            'FOR EACH ROW EXECUTE FUNCTION task_old_rows_frozen()', v_table);
    END LOOP;
END
$$;
