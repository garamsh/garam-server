-- Tasks as rows of the base (garam ADR-0475; garam-server ADR-0467,
-- ADR-0470).
--
-- What this adds:
--   tasks: one row a task. head and text are sealed.
--   task_people: who is in a task, and which of them only read it.
--   task_links: what a task links, by the service's name and its ID.
--   task_moves, task_questions, task_answers, task_comments: what was
--       said of a task, sealed in said.
--   task_changes: who changed a task, when and which parts, with no
--       word of it.
--   task_moving: an organization whose tasks are being moved here, and
--       once moved_at is set, one whose tasks are open.
--
-- Every sealed row is under its organization's space key and is never
-- in plaintext. The foreign key to cowork_space_keys keeps the version
-- a row is sealed under, from a server too that does not know these
-- tables. It is NO ACTION, so an organization goes with its tasks and
-- its keys at once. Each sealed table names the organization itself as
-- well: a row two cascades away is still there when its key is checked.
--
-- What this does to stored rows: nothing, the tables are new.
SET LOCAL lock_timeout = '5s';

CREATE TABLE tasks (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    version     bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    made_at     timestamptz NOT NULL DEFAULT now(),
    moved_at    timestamptz NOT NULL DEFAULT now(),
    done_at     timestamptz,
    head        bytea NOT NULL,
    text        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    UNIQUE (id, org_grn),
    CONSTRAINT tasks_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT tasks_sealed_check CHECK (
        octet_length(head) >= 33 AND substring(head FOR 5) = '\x01'::bytea || int4send(key_version)
        AND octet_length(text) >= 33 AND substring(text FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX tasks_of_org ON tasks (org_grn, key_version);

CREATE TABLE task_people (
    task_id uuid NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    who_grn text NOT NULL,
    reader  boolean NOT NULL DEFAULT false,
    PRIMARY KEY (task_id, who_grn)
);
CREATE INDEX task_people_who ON task_people (who_grn, task_id);

CREATE TABLE task_links (
    task_id uuid NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    service text NOT NULL CHECK (service <> ''),
    link_id text NOT NULL CHECK (link_id <> ''),
    seq     bigint GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (task_id, service, link_id)
);
CREATE INDEX task_links_linked ON task_links (service, link_id);

CREATE TABLE task_moves (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     uuid NOT NULL,
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    by_grn      text NOT NULL,
    errand_id   uuid,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (task_id, org_grn) REFERENCES tasks (id, org_grn) ON DELETE CASCADE,
    CONSTRAINT task_moves_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_moves_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_moves_of_task ON task_moves (task_id, seq DESC);
CREATE INDEX task_moves_of_org ON task_moves (org_grn, key_version);

CREATE TABLE task_questions (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id      uuid NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    by_grn       text NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    withdrawn_at timestamptz,
    said         bytea NOT NULL,
    key_version  integer NOT NULL CHECK (key_version >= 1),
    UNIQUE (task_id, id),
    FOREIGN KEY (task_id, org_grn) REFERENCES tasks (id, org_grn) ON DELETE CASCADE,
    CONSTRAINT task_questions_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_questions_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_questions_of_task ON task_questions (task_id, seq);
CREATE INDEX task_questions_of_org ON task_questions (org_grn, key_version);

-- One answer to a question, by the primary key.
CREATE TABLE task_answers (
    question_id uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     uuid NOT NULL,
    by_grn      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (task_id, question_id) REFERENCES task_questions (task_id, id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, org_grn) REFERENCES tasks (id, org_grn) ON DELETE CASCADE,
    CONSTRAINT task_answers_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_answers_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_answers_of_task ON task_answers (task_id);
CREATE INDEX task_answers_of_org ON task_answers (org_grn, key_version);

CREATE TABLE task_comments (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     uuid NOT NULL,
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    by_grn      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    edited_at   timestamptz,
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (task_id, org_grn) REFERENCES tasks (id, org_grn) ON DELETE CASCADE,
    CONSTRAINT task_comments_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_comments_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_comments_of_task ON task_comments (task_id, seq);
CREATE INDEX task_comments_of_org ON task_comments (org_grn, key_version);

CREATE TABLE task_changes (
    org_grn   text NOT NULL,
    task_id   uuid NOT NULL,
    version   bigint NOT NULL CHECK (version >= 1),
    by_grn    text,
    via       text NOT NULL CHECK (via IN ('person', 'bot', 'errand', 'garam')),
    errand_id uuid,
    parts     text[] NOT NULL CHECK (cardinality(parts) >= 1 AND parts <@ ARRAY[
                  'made', 'title', 'text', 'due', 'accountable', 'links', 'readers', 'move', 'question', 'answer']),
    at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, version),
    FOREIGN KEY (task_id, org_grn) REFERENCES tasks (id, org_grn) ON DELETE CASCADE,
    CHECK (errand_id IS NULL OR via = 'errand'),
    CHECK (by_grn IS NULL OR via <> 'garam')
);

-- No row is an organization not yet moved, whose tasks no route opens.
CREATE TABLE task_moving (
    org_grn    text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    started_at timestamptz NOT NULL DEFAULT now(),
    moved_at   timestamptz
);
