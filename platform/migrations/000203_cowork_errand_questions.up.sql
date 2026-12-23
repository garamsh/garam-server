-- What an errand's bot asks its owner, the answer, and what the owner
-- lets it do (garam ADR-0398 decision 9; garam-server ADR-0395
-- decisions 14 and 15).
--
-- cowork_errand_questions: said is what is asked, sealed under the
--     task's page: the words, the pages it is about and, of each, who
--     would come to read what is copied from it, as it was then.
-- cowork_errand_answers: the owner's, one for each.
-- cowork_errand_pages: a page the owner let the errand have, for the
--     readers the question named and nobody else. opens is a page the
--     bot may read by it; the other kind is one it had read, and holds
--     in that conversation alone. A row counts while its errand is live.
SET LOCAL lock_timeout = '5s';

CREATE TABLE cowork_errand_questions (
    id           uuid PRIMARY KEY,
    node_id      uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    owner_grn    text NOT NULL,
    errand_id    uuid NOT NULL,
    conversation integer NOT NULL CHECK (conversation > 0),
    at           timestamptz NOT NULL DEFAULT now(),
    said         bytea NOT NULL,
    key_version  integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    UNIQUE (node_id, id),
    FOREIGN KEY (owner_grn, errand_id) REFERENCES cowork_errands (owner_grn, id) ON DELETE CASCADE
);

CREATE INDEX cowork_errand_questions_errand ON cowork_errand_questions (owner_grn, errand_id, seq DESC);

CREATE TABLE cowork_errand_answers (
    node_id     uuid NOT NULL,
    question_id uuid NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    PRIMARY KEY (node_id, question_id),
    FOREIGN KEY (node_id, question_id) REFERENCES cowork_errand_questions (node_id, id) ON DELETE CASCADE
);

CREATE TABLE cowork_errand_pages (
    owner_grn    text NOT NULL,
    errand_id    uuid NOT NULL,
    question_id  uuid NOT NULL REFERENCES cowork_errand_questions (id) ON DELETE CASCADE,
    page_id      uuid NOT NULL,
    conversation integer NOT NULL CHECK (conversation > 0),
    opens        boolean NOT NULL,
    readers      text[] NOT NULL,
    PRIMARY KEY (owner_grn, errand_id, question_id, page_id)
);

CREATE INDEX cowork_errand_pages_question ON cowork_errand_pages (question_id);

DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['cowork_errand_questions', 'cowork_errand_answers'] LOOP
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (key_version = 0
            OR octet_length(said) >= 33 AND substring(said FOR 5) = ''\x01''::bytea || int4send(key_version))', t, t || '_sealed_check');
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_insert AFTER INSERT ON %I REFERENCING NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_update AFTER UPDATE ON %I REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
        EXECUTE format('CREATE TRIGGER cowork_page_bytes_delete AFTER DELETE ON %I REFERENCING OLD TABLE AS old_rows
            FOR EACH STATEMENT EXECUTE FUNCTION cowork_page_bytes_add(''node_id'', ''octet_length(said)'')', t);
    END LOOP;
END;
$$;

CREATE INDEX cowork_errand_questions_unsealed_idx ON cowork_errand_questions (id) WHERE key_version = 0;
CREATE INDEX cowork_errand_answers_unsealed_idx ON cowork_errand_answers (question_id) WHERE key_version = 0;

-- Whether the owner had the next run begin a new conversation.
ALTER TABLE cowork_errands ADD COLUMN start_over boolean NOT NULL DEFAULT false;

-- The audit of what an owner let an errand have, which outlives the
-- pages: the page, whether the bot may read it by that, and whom it was
-- let be told to. A row with let_page is no change of the errand.
ALTER TABLE cowork_errand_events
    ADD COLUMN let_page    uuid,
    ADD COLUMN let_opens   boolean,
    ADD COLUMN let_readers text[];

CREATE FUNCTION cowork_errand_let_recorded() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO cowork_errand_events (org_grn, owner_grn, errand_id, node_id, bot_grn, state, run, session_id, let_page, let_opens, let_readers)
    SELECT e.org_grn, e.owner_grn, e.id, e.node_id, e.bot_grn, e.state, e.runs, e.session_id, NEW.page_id, NEW.opens, NEW.readers
    FROM cowork_errands e WHERE e.owner_grn = NEW.owner_grn AND e.id = NEW.errand_id;
    RETURN NULL;
END
$$;

CREATE TRIGGER cowork_errand_let AFTER INSERT ON cowork_errand_pages
    FOR EACH ROW EXECUTE FUNCTION cowork_errand_let_recorded();
