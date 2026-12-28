-- Tasks as rows of the base (garam ADR-0475; garam-server ADR-0467,
-- ADR-0470).
--
-- What this adds:
--   tasks: one row a task. head and text are sealed.
--   task_people: who is in a task, and why: a party to it, asked a
--       question of it, or added as a reader. A bot's owner has no row
--       and is found by the bot when the task is read.
--   task_links: what a task links, by the service's name, the GRN of
--       the thing without its locator, and the locator.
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
    id          text NOT NULL CHECK (id ~ '^[A-Za-z0-9_-]{1,64}$'),
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    version     bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
    made_at     timestamptz NOT NULL DEFAULT now(),
    moved_at    timestamptz NOT NULL DEFAULT now(),
    done_at     timestamptz,
    head        bytea NOT NULL,
    text        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    PRIMARY KEY (org_grn, id),
    CONSTRAINT tasks_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT tasks_sealed_check CHECK (
        octet_length(head) >= 33 AND substring(head FOR 5) = '\x01'::bytea || int4send(key_version)
        AND octet_length(text) >= 33 AND substring(text FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX tasks_of_org ON tasks (org_grn, key_version);

CREATE TABLE task_people (
    org_grn text NOT NULL,
    task_id text NOT NULL,
    who_grn text NOT NULL,
    -- party: its assignee, accountable or who asked for it, now. asked:
    -- was asked a question of it, which stays once answered. reader:
    -- added as a reader, which stays while they are a party too.
    party   boolean NOT NULL DEFAULT false,
    asked   boolean NOT NULL DEFAULT false,
    reader  boolean NOT NULL DEFAULT false,
    CONSTRAINT task_people_why_check CHECK (party OR asked OR reader),
    PRIMARY KEY (org_grn, task_id, who_grn),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);
CREATE INDEX task_people_who ON task_people (who_grn, org_grn);

CREATE TABLE task_links (
    org_grn text NOT NULL,
    task_id text NOT NULL,
    service text NOT NULL CHECK (service <> ''),
    target  text NOT NULL CHECK (target <> '' AND strpos(target, '#') = 0),
    locator text NOT NULL DEFAULT '',
    seq     bigint GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (org_grn, task_id, target, locator),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE
);
CREATE INDEX task_links_linked ON task_links (org_grn, target);

CREATE TABLE task_moves (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     text NOT NULL,
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    -- NULL is garam.
    by_grn      text,
    errand_id   uuid,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_moves_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_moves_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_moves_of_task ON task_moves (org_grn, task_id, seq DESC);
CREATE INDEX task_moves_of_org ON task_moves (org_grn, key_version);

CREATE TABLE task_questions (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id      text NOT NULL,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    by_grn       text NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    withdrawn_at timestamptz,
    said         bytea NOT NULL,
    key_version  integer NOT NULL CHECK (key_version >= 1),
    UNIQUE (org_grn, task_id, id),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_questions_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_questions_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_questions_of_task ON task_questions (org_grn, task_id, seq);
CREATE INDEX task_questions_of_org ON task_questions (org_grn, key_version);

-- One answer to a question, by the primary key.
CREATE TABLE task_answers (
    question_id uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     text NOT NULL,
    by_grn      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (org_grn, task_id, question_id) REFERENCES task_questions (org_grn, task_id, id) ON DELETE CASCADE,
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_answers_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_answers_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_answers_of_task ON task_answers (org_grn, task_id);
CREATE INDEX task_answers_of_org ON task_answers (org_grn, key_version);

CREATE TABLE task_comments (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    task_id     text NOT NULL,
    seq         bigint GENERATED ALWAYS AS IDENTITY,
    by_grn      text NOT NULL,
    -- The errand the bot that wrote it was on.
    errand_id   uuid,
    at          timestamptz NOT NULL DEFAULT now(),
    edited_at   timestamptz,
    said        bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_comments_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT task_comments_sealed_check CHECK (
        octet_length(said) >= 33 AND substring(said FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX task_comments_of_task ON task_comments (org_grn, task_id, seq);
CREATE INDEX task_comments_of_org ON task_comments (org_grn, key_version);

CREATE TABLE task_changes (
    org_grn   text NOT NULL,
    task_id   text NOT NULL,
    version   bigint NOT NULL CHECK (version >= 1),
    by_grn    text,
    via       text NOT NULL CHECK (via IN ('person', 'bot', 'errand', 'garam')),
    errand_id uuid,
    parts     text[] NOT NULL CHECK (cardinality(parts) >= 1 AND parts <@ ARRAY[
                  'made', 'title', 'text', 'due', 'accountable', 'links', 'readers', 'move', 'question', 'answer']),
    at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_grn, task_id, version),
    FOREIGN KEY (org_grn, task_id) REFERENCES tasks (org_grn, id) ON DELETE CASCADE,
    CONSTRAINT task_changes_errand_check CHECK ((via = 'errand') = (errand_id IS NOT NULL)),
    CONSTRAINT task_changes_garam_check CHECK (by_grn IS NULL OR via <> 'garam')
);

-- No row is an organization not yet moved, whose tasks no route opens.
CREATE TABLE task_moving (
    org_grn    text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    started_at timestamptz NOT NULL DEFAULT now(),
    moved_at   timestamptz
);
