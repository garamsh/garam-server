-- Errands over tasks (garam ADR-0475; garam-server ADR-0467 decision
-- 16, ADR-0492).
--
-- task_errands and its three tables are the base's, as the errands of a
-- page are Cowork's: one row a press, which outlives its task and its
-- bot, its audit, what the bot asked its owner and the owner's answers.
-- What a conversation read and which pages its owner let it have stay
-- in cowork_errand_reads and cowork_errand_pages, by the task's ID.
--
-- What this does to stored rows: the new tables are empty. The two
-- tables of Cowork's lose the foreign key to what is now the base's as
-- well as theirs, and take the organization of their parent, which is
-- written into every row there is.
--
-- Until it commits, cowork_errand_reads, cowork_errand_pages,
-- cowork_nodes and cowork_errand_questions are locked against reading
-- and writing, and orgs, org_members, sessions, personal_bots, tasks
-- and cowork_space_keys against writing. The first four are taken
-- first.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

-- What follows, up to the base's tables, is Cowork's: each writes, or
-- guards, a table of its own.
ALTER TABLE cowork_errand_reads DROP CONSTRAINT cowork_errand_reads_node_id_fkey;
ALTER TABLE cowork_errand_pages DROP CONSTRAINT cowork_errand_pages_question_id_fkey;

-- An ID is a page's, a task's or both, and a task's is its
-- organization's own: another organization may make one with it. So a
-- row says which organization's it is, and is matched with that.
ALTER TABLE cowork_errand_reads ADD COLUMN org_grn text;
UPDATE cowork_errand_reads r SET org_grn = n.org_grn FROM cowork_nodes n WHERE n.id = r.node_id;
ALTER TABLE cowork_errand_reads ALTER COLUMN org_grn SET NOT NULL,
    DROP CONSTRAINT cowork_errand_reads_pkey,
    ADD PRIMARY KEY (node_id, org_grn, bot_grn, conversation, page_id);
ALTER TABLE cowork_errand_pages ADD COLUMN org_grn text;
UPDATE cowork_errand_pages p SET org_grn = n.org_grn
FROM cowork_errand_questions q JOIN cowork_nodes n ON n.id = q.node_id WHERE q.id = p.question_id;
ALTER TABLE cowork_errand_pages ALTER COLUMN org_grn SET NOT NULL;

-- What a conversation read is keyed by an ID that is a page's, a task's
-- or, of a task that was a page, both. It goes with the last of them:
-- a page's rows are kept while its task is there, and a task's while
-- the page still has an errand of before, which the way back of the
-- move goes on with. Two transactions that delete one each wait here,
-- so that the later one sees the other gone.
CREATE FUNCTION cowork_errand_reads_of_page_gone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM cowork_errand_reads WHERE node_id = OLD.id AND org_grn = OLD.org_grn) THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('errand reads ' || OLD.org_grn || ' ' || OLD.id, 0));
        IF NOT EXISTS (SELECT 1 FROM tasks WHERE org_grn = OLD.org_grn AND id = OLD.id) THEN
            DELETE FROM cowork_errand_reads WHERE node_id = OLD.id AND org_grn = OLD.org_grn;
        END IF;
    END IF;
    RETURN NULL;
END
$$;

CREATE FUNCTION cowork_errand_reads_of_task_gone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM cowork_errand_reads WHERE node_id = OLD.id AND org_grn = OLD.org_grn) THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('errand reads ' || OLD.org_grn || ' ' || OLD.id, 0));
        IF NOT EXISTS (SELECT 1 FROM cowork_nodes WHERE id = OLD.id AND org_grn = OLD.org_grn)
           OR NOT EXISTS (SELECT 1 FROM cowork_errands WHERE node_id = OLD.id AND org_grn = OLD.org_grn) THEN
            DELETE FROM cowork_errand_reads WHERE node_id = OLD.id AND org_grn = OLD.org_grn;
        END IF;
    END IF;
    RETURN NULL;
END
$$;

-- A question of a task that was a page's keeps its ID, so what was let
-- by it goes with the last of the two as well. A page's question does
-- not say its organization; the rows let by it do.
CREATE FUNCTION cowork_errand_pages_of_question_gone() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    org text;
BEGIN
    FOR org IN SELECT DISTINCT org_grn FROM cowork_errand_pages WHERE question_id = OLD.id ORDER BY org_grn LOOP
        PERFORM pg_advisory_xact_lock(hashtextextended('errand pages ' || org || ' ' || OLD.id, 0));
        IF NOT EXISTS (SELECT 1 FROM cowork_errand_questions q JOIN cowork_nodes n ON n.id = q.node_id
                       WHERE q.id = OLD.id AND n.org_grn = org)
           AND NOT EXISTS (SELECT 1 FROM task_errand_questions WHERE id = OLD.id AND org_grn = org) THEN
            DELETE FROM cowork_errand_pages WHERE question_id = OLD.id AND org_grn = org;
        END IF;
    END LOOP;
    RETURN NULL;
END
$$;

-- What the foreign keys did for a row put in: its parent is held until
-- the row is there, and one with no parent is refused. A server of the
-- release before puts in a page's rows and does not know the
-- organization, which is then the parent's.
CREATE FUNCTION cowork_errand_reads_held() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.org_grn IS NULL THEN
        SELECT org_grn INTO NEW.org_grn FROM cowork_nodes WHERE id = NEW.node_id;
    END IF;
    PERFORM 1 FROM tasks WHERE org_grn = NEW.org_grn AND id = NEW.node_id FOR KEY SHARE;
    IF FOUND THEN
        RETURN NEW;
    END IF;
    PERFORM 1 FROM cowork_nodes WHERE id = NEW.node_id AND org_grn = NEW.org_grn FOR KEY SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no task or page %', NEW.node_id
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'cowork_errand_reads_node_id_fkey';
    END IF;
    RETURN NEW;
END
$$;

CREATE FUNCTION cowork_errand_pages_held() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.org_grn IS NULL THEN
        SELECT n.org_grn INTO NEW.org_grn
        FROM cowork_errand_questions q JOIN cowork_nodes n ON n.id = q.node_id WHERE q.id = NEW.question_id;
    END IF;
    PERFORM 1 FROM task_errand_questions WHERE id = NEW.question_id AND org_grn = NEW.org_grn FOR KEY SHARE;
    IF FOUND THEN
        RETURN NEW;
    END IF;
    PERFORM 1 FROM cowork_errand_questions q JOIN cowork_nodes n ON n.id = q.node_id
    WHERE q.id = NEW.question_id AND n.org_grn = NEW.org_grn FOR KEY SHARE OF q;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'no question %', NEW.question_id
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'cowork_errand_pages_question_id_fkey';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER cowork_errand_reads_go_with_page AFTER DELETE ON cowork_nodes
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_reads_of_page_gone();
CREATE TRIGGER cowork_errand_pages_go_with_question AFTER DELETE ON cowork_errand_questions
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_pages_of_question_gone();
CREATE TRIGGER cowork_errand_reads_parent BEFORE INSERT ON cowork_errand_reads
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_reads_held();
CREATE TRIGGER cowork_errand_pages_parent BEFORE INSERT ON cowork_errand_pages
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_pages_held();

-- An organization's deletion, as 000216 had it but for one order: the
-- errands go before their record, so that a change still being written
-- to one is waited for and its record goes with the rest.
CREATE OR REPLACE FUNCTION forget_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM messages
    WHERE split_part(recipient_grn, '/', 1) = 'grn:' || grn_id(OLD.grn)
       OR split_part(sender_grn, '/', 1) = 'grn:' || grn_id(OLD.grn);
    DELETE FROM cowork_errands WHERE org_grn = OLD.grn;
    DELETE FROM cowork_errand_events WHERE org_grn = OLD.grn;
    -- A send between two organizations is on record for both. The other
    -- one keeps it; the cascade takes what names nobody else.
    UPDATE audit_send_events SET sender_org = NULL
    WHERE sender_org = OLD.grn AND recipient_org <> OLD.grn;
    UPDATE audit_send_events SET recipient_org = NULL
    WHERE recipient_org = OLD.grn AND sender_org <> OLD.grn;
    UPDATE installation_endings SET kind = 'app_owner_deleted' WHERE owner_grn = OLD.grn AND with_owner;
    RETURN OLD;
END;
$$;

-- The base's tables.
CREATE TABLE task_errands (
    owner_grn    text NOT NULL,
    id           uuid NOT NULL,
    org_grn      text NOT NULL,
    task_id      uuid NOT NULL,
    bot_grn      text NOT NULL,
    -- The bot's name and look when it was picked.
    bot_name     text NOT NULL,
    bot_look     jsonb CHECK (jsonb_typeof(bot_look) = 'object'),
    state        text NOT NULL DEFAULT 'waiting'
        CHECK (state IN ('waiting', 'working', 'asking', 'stopped', 'over')),
    since        timestamptz NOT NULL DEFAULT now(),
    runs         integer NOT NULL DEFAULT 0 CHECK (runs >= 0),
    made_at      timestamptz NOT NULL DEFAULT now(),
    over_why     text CHECK (over_why IN
        ('released', 'replaced', 'reassigned', 'returned', 'done', 'page_gone', 'bot_off', 'bot_gone', 'left',
         'device_gone', 'unreadable')),
    session_id   uuid,
    run_key      text CHECK (run_key ~ '^[A-Za-z0-9_-]{43}$'),
    heard_at     timestamptz,
    conversation integer CHECK (conversation > 0),
    fresh        boolean NOT NULL DEFAULT false,
    stopped_why  text CHECK (stopped_why IN ('failed', 'cut_off', 'unheard', 'waited')),
    start_over   boolean NOT NULL DEFAULT false,
    -- The number of the run that holds no outside words (ADR-0481), as
    -- its PC said and nothing garam knows of gainsaid. Any other run
    -- bears their mark, one a server of before began among them.
    clean_run    integer,
    -- Since when the task is deleted, or the owner is out of the
    -- organization.
    gone_at      timestamptz,
    left_at      timestamptz,
    PRIMARY KEY (owner_grn, id),
    CONSTRAINT task_errands_over CHECK ((state = 'over') = (over_why IS NOT NULL)),
    CONSTRAINT task_errands_run CHECK (state <> 'working'
        OR runs > 0 AND session_id IS NOT NULL AND run_key IS NOT NULL AND heard_at IS NOT NULL AND conversation IS NOT NULL)
);
CREATE UNIQUE INDEX task_errands_live ON task_errands (org_grn, task_id) WHERE state <> 'over';
CREATE INDEX task_errands_task ON task_errands (org_grn, task_id, bot_grn);
CREATE INDEX task_errands_bot ON task_errands (bot_grn, id);
CREATE INDEX task_errands_live_owner ON task_errands (owner_grn, org_grn) WHERE state <> 'over';
CREATE INDEX task_errands_live_bot ON task_errands (bot_grn) WHERE state <> 'over';
CREATE INDEX task_errands_live_session ON task_errands (session_id) WHERE state <> 'over' AND session_id IS NOT NULL;

CREATE TABLE task_errand_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn     text NOT NULL,
    owner_grn   text NOT NULL,
    errand_id   uuid NOT NULL,
    task_id     uuid NOT NULL,
    bot_grn     text NOT NULL,
    state       text NOT NULL,
    why         text,
    at          timestamptz NOT NULL DEFAULT now(),
    run         integer,
    session_id  uuid,
    let_page    uuid,
    let_opens   boolean,
    let_readers text[]
);
CREATE INDEX task_errand_events_errand ON task_errand_events (owner_grn, errand_id, id);
CREATE INDEX task_errand_events_org ON task_errand_events (org_grn);
CREATE INDEX task_errands_org ON task_errands (org_grn);

CREATE TABLE task_errand_questions (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id      uuid NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    owner_grn    text NOT NULL,
    errand_id    uuid NOT NULL,
    conversation integer NOT NULL CHECK (conversation > 0),
    at           timestamptz NOT NULL DEFAULT now(),
    said         bytea NOT NULL,
    key_version  integer NOT NULL CHECK (key_version >= 1),
    -- NULL is not known, which reads as true (garam ADR-0481).
    outside      boolean,
    UNIQUE (org_grn, task_id, id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    FOREIGN KEY (owner_grn, errand_id) REFERENCES task_errands (owner_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_errand_questions_space_key_fkey FOREIGN KEY (org_grn, key_version)
        REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_errand_questions_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_errand_questions_errand ON task_errand_questions (owner_grn, errand_id, seq DESC);
CREATE INDEX task_errand_questions_of_org ON task_errand_questions (org_grn, key_version);

CREATE TABLE task_errand_answers (
    question_id uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     uuid NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    outside     boolean,
    FOREIGN KEY (org_grn, task_id, question_id) REFERENCES task_errand_questions (org_grn, task_id, id)
        ON DELETE CASCADE,
    CONSTRAINT task_errand_answers_space_key_fkey FOREIGN KEY (org_grn, key_version)
        REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_errand_answers_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_errand_answers_of_task ON task_errand_answers (org_grn, task_id);
CREATE INDEX task_errand_answers_of_org ON task_errand_answers (org_grn, key_version);

-- What the bot asks and what is answered are words of the task, so they
-- are marked as a comment is, and the task with them.
CREATE FUNCTION task_marked_by_errand() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF current_setting('garam.writer', true) IS DISTINCT FROM 'kept' AND NEW.outside IS DISTINCT FROM false THEN
        UPDATE tasks SET outside = NEW.outside
        WHERE org_grn = NEW.org_grn AND id = NEW.task_id
          AND (outside IS false OR outside IS NULL AND NEW.outside);
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER task_errand_questions_marked BEFORE INSERT OR UPDATE OF said ON task_errand_questions
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER task_errand_questions_mark_task AFTER INSERT ON task_errand_questions
    FOR EACH ROW EXECUTE FUNCTION task_marked_by_errand();
CREATE TRIGGER task_errand_questions_mark_rises BEFORE UPDATE OF outside ON task_errand_questions
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();
CREATE TRIGGER task_errand_answers_marked BEFORE INSERT OR UPDATE OF said ON task_errand_answers
    FOR EACH ROW EXECUTE FUNCTION words_marked('org_grn');
CREATE TRIGGER task_errand_answers_mark_task AFTER INSERT ON task_errand_answers
    FOR EACH ROW EXECUTE FUNCTION task_marked_by_errand();
CREATE TRIGGER task_errand_answers_mark_rises BEFORE UPDATE OF outside ON task_errand_answers
    FOR EACH ROW WHEN (NOT NEW.outside AND OLD.outside IS DISTINCT FROM false) EXECUTE FUNCTION words_mark_rises();

CREATE FUNCTION task_errand_recorded() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO task_errand_events (org_grn, owner_grn, errand_id, task_id, bot_grn, state, why, run, session_id)
    VALUES (NEW.org_grn, NEW.owner_grn, NEW.id, NEW.task_id, NEW.bot_grn, NEW.state,
        CASE NEW.state WHEN 'stopped' THEN NEW.stopped_why ELSE NEW.over_why END, NEW.runs, NEW.session_id);
    RETURN NULL;
END
$$;
CREATE TRIGGER task_errand_made AFTER INSERT ON task_errands
    FOR EACH ROW EXECUTE FUNCTION task_errand_recorded();
CREATE TRIGGER task_errand_changed AFTER UPDATE OF state ON task_errands
    FOR EACH ROW WHEN (OLD.state <> NEW.state) EXECUTE FUNCTION task_errand_recorded();

-- What ends an errand: the base's, on the base's tables.
CREATE FUNCTION task_errands_of_task_end() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE task_errands SET state = 'over', since = now(), over_why = 'page_gone'
    WHERE org_grn = OLD.org_grn AND task_id = OLD.id AND state <> 'over';
    UPDATE task_errands SET gone_at = now() WHERE org_grn = OLD.org_grn AND task_id = OLD.id;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_errands_end_with_task AFTER DELETE ON tasks
    FOR EACH ROW EXECUTE FUNCTION task_errands_of_task_end();

CREATE FUNCTION task_errands_of_session_end() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE task_errands SET state = 'over', since = now(), over_why = 'device_gone'
    WHERE session_id = OLD.id AND state <> 'over';
    RETURN NULL;
END
$$;
CREATE TRIGGER task_errands_end_with_session AFTER DELETE ON sessions
    FOR EACH ROW EXECUTE FUNCTION task_errands_of_session_end();

CREATE FUNCTION task_errands_of_bot_end() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE task_errands
    SET state = 'over', since = now(), over_why = CASE TG_OP WHEN 'DELETE' THEN 'bot_gone' ELSE 'bot_off' END
    WHERE bot_grn = OLD.grn AND state <> 'over';
    RETURN NULL;
END
$$;
CREATE TRIGGER task_errands_end_with_switch AFTER UPDATE OF switched_off_at ON personal_bots
    FOR EACH ROW WHEN (OLD.switched_off_at IS NULL AND NEW.switched_off_at IS NOT NULL)
    EXECUTE FUNCTION task_errands_of_bot_end();
CREATE TRIGGER task_errands_end_with_bot AFTER DELETE ON personal_bots
    FOR EACH ROW EXECUTE FUNCTION task_errands_of_bot_end();

CREATE FUNCTION task_errands_of_member_end() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE task_errands SET state = 'over', since = now(), over_why = 'left'
    WHERE owner_grn = OLD.user_grn AND org_grn = OLD.org_grn AND state <> 'over';
    IF TG_OP = 'DELETE' THEN
        UPDATE task_errands SET left_at = now() WHERE owner_grn = OLD.user_grn AND org_grn = OLD.org_grn;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER task_errands_end_with_suspension AFTER UPDATE OF suspended_at ON org_members
    FOR EACH ROW WHEN (OLD.suspended_at IS NULL AND NEW.suspended_at IS NOT NULL)
    EXECUTE FUNCTION task_errands_of_member_end();
CREATE TRIGGER task_errands_end_with_member AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION task_errands_of_member_end();

-- Before the cascade, so that what ends with the organization's members
-- and bots finds no errand to write an event of. The errands go before
-- their record, so that a change still being written to one is waited
-- for and its record goes with the rest.
CREATE FUNCTION task_errands_of_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM task_errands WHERE org_grn = OLD.grn;
    DELETE FROM task_errand_events WHERE org_grn = OLD.grn;
    RETURN OLD;
END
$$;
CREATE TRIGGER orgs_leave_no_task_errand BEFORE DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION task_errands_of_deleted_org();

-- Cowork's again, on the base's tables.
CREATE TRIGGER cowork_errand_reads_go_with_task AFTER DELETE ON tasks
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_reads_of_task_gone();
CREATE TRIGGER cowork_errand_pages_go_with_task_question AFTER DELETE ON task_errand_questions
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_pages_of_question_gone();
