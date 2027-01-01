-- A bot starts on what came to its Inbox (garam ADR-0481 decisions 2,
-- 3, 15 and 16; ADR-0475 decisions 1 and 8 to 10).
--
-- What this adds:
--   inbox_rows.started: whether a run was started for the row. What
--       waits for a bot is its rows where it is not set.
--   inbox_rows.weigh_after: a row that could not start a run is not
--       read again before this.
--   bot_run_rows: the rows a run was started for.
--   bot_runs.conversation, depth and restarted_at, and the ending
--       set_aside.
--   bot_runs.task_version: of a run of given work, the version its task
--       stood at. A turn that did not begin is weighed again where the
--       task moved on.
--   bot_run_askers.added_midway: who came to a run by writing to its
--       task while it was in hand. Only those who asked from the start
--       count for whether a later run goes on in its conversation.
--   bot_chat_turns.kind and begun_at. A turn nobody typed is of no
--       message, and has the largest message_seq there is.
--   task_changes.depth and task_comments.depth: of a write by a run,
--       the run's.
--   task_comments.asked_for: of a write by a run, everybody who asked
--       in it, as task_changes.asked_for is of its writes.
--
-- What this does to stored rows: every row of the Inbox there is counts
-- as started, so that nothing of before starts a bot.
--
-- A server of the release before hands out no turn with no message, as
-- it joins a turn to its message. Its count of spent turns does not look
-- at the kind, so a turn of given work that spent its attempts fails its
-- polls: going back to that release takes this migration down with it.
--
-- The tables it changes are locked first, in the order their writers
-- take them, so that the two cannot wait for each other. A lock that is
-- not had in 5 seconds is given up, and asked for again, 12 times in
-- all, as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE bot_chat_turns, bot_runs, bot_run_askers IN SHARE ROW EXCLUSIVE MODE;
            LOCK TABLE task_changes, task_comments, inbox_rows IN ACCESS EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

ALTER TABLE task_changes ADD COLUMN depth integer;
ALTER TABLE task_comments ADD COLUMN depth integer, ADD COLUMN asked_for text[];

ALTER TABLE inbox_rows ADD COLUMN started boolean NOT NULL DEFAULT true;
ALTER TABLE inbox_rows ALTER COLUMN started SET DEFAULT false;
ALTER TABLE inbox_rows ADD COLUMN weigh_after timestamptz;
CREATE INDEX inbox_rows_waiting ON inbox_rows (owner_grn, seq) WHERE NOT started;

ALTER TABLE bot_runs
    ADD COLUMN conversation text,
    ADD COLUMN depth integer NOT NULL DEFAULT 0 CHECK (depth >= 0),
    ADD COLUMN restarted_at timestamptz,
    ADD COLUMN task_version bigint,
    DROP CONSTRAINT bot_runs_ended_check;
ALTER TABLE bot_runs ADD CONSTRAINT bot_runs_ended_check
    CHECK (ended IN ('done', 'failed', 'stopped', 'cut_off', 'not_begun', 'not_chosen', 'set_aside')) NOT VALID;
ALTER TABLE bot_runs VALIDATE CONSTRAINT bot_runs_ended_check;
CREATE INDEX bot_runs_of_conversation ON bot_runs (bot_grn, conversation) WHERE conversation IS NOT NULL;
-- What the hourly limit of an organization counts.
CREATE INDEX bot_runs_starts_of_org ON bot_runs (org_grn, begun_at) WHERE kind IN ('given', 'automation', 'wait');
ALTER TABLE bot_run_askers ADD COLUMN added_midway boolean NOT NULL DEFAULT false;

CREATE TABLE bot_run_rows (
    run_id uuid NOT NULL REFERENCES bot_runs (id) ON DELETE CASCADE,
    row_id uuid NOT NULL REFERENCES inbox_rows (id) ON DELETE CASCADE,
    PRIMARY KEY (run_id, row_id)
);
CREATE INDEX bot_run_rows_of_row ON bot_run_rows (row_id);

ALTER TABLE bot_chat_turns
    ALTER COLUMN message_id DROP NOT NULL,
    ADD COLUMN kind text NOT NULL DEFAULT 'chat' CHECK (kind IN ('chat', 'given', 'automation', 'wait')),
    ADD COLUMN begun_at timestamptz;
ALTER TABLE bot_chat_turns ADD CONSTRAINT bot_chat_turns_message_check
    CHECK (kind <> 'chat' OR message_id IS NOT NULL) NOT VALID;
ALTER TABLE bot_chat_turns VALIDATE CONSTRAINT bot_chat_turns_message_check;

-- What a run writes is one deeper than what started the run, which is
-- read of the run whose ID the transaction writes as.
CREATE FUNCTION words_deep() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_writer text := coalesce(current_setting('garam.writer', true), '');
BEGIN
    IF v_writer = 'kept' THEN
        RETURN NEW;
    END IF;
    IF v_writer = '' OR v_writer = 'garam' OR starts_with(v_writer, 'grn:') THEN
        NEW.depth := NULL;
        IF TG_TABLE_NAME = 'task_comments' THEN
            NEW.asked_for := NULL;
        END IF;
    ELSE
        SELECT r.depth INTO NEW.depth FROM bot_runs r WHERE r.id = v_writer::uuid;
        IF TG_TABLE_NAME = 'task_comments' THEN
            NEW.asked_for := ARRAY(SELECT a.who_grn FROM bot_run_askers a WHERE a.run_id = v_writer::uuid);
        END IF;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER task_changes_deep BEFORE INSERT OR UPDATE OF at ON task_changes
    FOR EACH ROW EXECUTE FUNCTION words_deep();
CREATE TRIGGER task_comments_deep BEFORE INSERT OR UPDATE OF said ON task_comments
    FOR EACH ROW EXECUTE FUNCTION words_deep();
