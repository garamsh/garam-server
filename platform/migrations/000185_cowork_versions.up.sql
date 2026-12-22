-- Edits, versions and take-backs of a Cowork page (ADR-0356 decision 13,
-- ADR-0380).
--
-- What this adds: cowork_node_versions.name and opened_at; one row in
-- cowork_changes for every change to a page, naming who made it and what
-- for; the Yjs states folded over, in cowork_live_checkpoints, beside the
-- updates, which a fold no longer deletes; the blocks a bot is writing;
-- when each bot wrote; and what a change tells a person.
--
-- What this does to stored rows: no value is changed or dropped. Every
-- page gets one row in cowork_changes for the version it stands at, so
-- what changes after this is read from there on.

LOCK TABLE cowork_nodes, cowork_node_versions, cowork_live_states, cowork_live_updates IN SHARE ROW EXCLUSIVE MODE;

-- opened_at is set on a version later changes may still be taken into: an
-- automatic one nobody has named.
ALTER TABLE cowork_node_versions
    ADD COLUMN name      bytea,
    ADD COLUMN opened_at timestamptz,
    DROP CONSTRAINT cowork_node_versions_kind_check,
    ADD CONSTRAINT cowork_node_versions_kind_check
        CHECK (kind IN ('create', 'edit', 'properties', 'sheet', 'move', 'trash', 'restore', 'file', 'run', 'live',
                        'revert', 'takeBack'));

-- One change to a page: a Yjs update or a field write. version is the
-- number the page took with it, revision the live revision its update was
-- kept at. was is what the title, the values and the sheet it changed
-- held before it. No fold and no automatic version joins or deletes
-- these rows: a status's changes are read one by one. A marker stands for every change made before this
-- table was.
CREATE TABLE cowork_changes (
    id              uuid PRIMARY KEY,
    node_id         uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    seq             bigint GENERATED ALWAYS AS IDENTITY,
    version         integer NOT NULL CHECK (version >= 1),
    revision        bigint CHECK (revision >= 0),
    by_grn          text NOT NULL,
    cause           text CHECK (cause IN ('item', 'revert', 'takeBack')),
    cause_page      uuid,
    cause_version   integer,
    cause_at        timestamptz,
    cause_principal text,
    note            bytea,
    was             bytea,
    key_version     integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    marker          boolean NOT NULL DEFAULT false,
    at              timestamptz NOT NULL
);

CREATE INDEX cowork_changes_node_idx ON cowork_changes (node_id, version, seq);

INSERT INTO cowork_changes (id, node_id, version, revision, by_grn, marker, at)
SELECT gen_random_uuid(), n.id, n.version,
       (SELECT greatest(s.revision, (SELECT max(u.revision) FROM cowork_live_updates u WHERE u.node_id = s.node_id))
        FROM cowork_live_states s WHERE s.node_id = n.id),
       n.editor_grn, true, n.changed_at
FROM cowork_nodes n;

-- A state a fold went on from: with the updates after it, the page as it
-- was at any revision since.
CREATE TABLE cowork_live_checkpoints (
    node_id     uuid NOT NULL REFERENCES cowork_live_states (node_id) ON DELETE CASCADE,
    revision    bigint NOT NULL CHECK (revision >= 0),
    state       bytea NOT NULL,
    key_version integer NOT NULL DEFAULT 0 CHECK (key_version >= 0),
    PRIMARY KEY (node_id, revision)
);

CREATE INDEX cowork_live_updates_editor_idx ON cowork_live_updates (node_id, editor_grn, revision DESC);

-- A block a bot is writing, by its ID, until a time.
CREATE TABLE cowork_block_marks (
    node_id uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    block   text NOT NULL CHECK (char_length(block) <= 64),
    bot_grn text NOT NULL,
    until   timestamptz NOT NULL,
    PRIMARY KEY (node_id, block)
);

-- When a bot wrote in an organization in the last minute.
CREATE TABLE cowork_bot_writes (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn text NOT NULL,
    at      timestamptz[] NOT NULL,
    PRIMARY KEY (org_grn, bot_grn)
);

-- What a change to a page tells a person who did not make it: one for
-- each page and person, the latest. It holds no title and no text; those
-- are opened when it is read.
CREATE TABLE cowork_notices (
    id       uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    node_id  uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    user_grn text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    by_grn   text NOT NULL,
    kind     text NOT NULL CHECK (kind IN ('mentioned', 'assigned', 'review', 'done')),
    at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, user_grn)
);

CREATE INDEX cowork_notices_user_idx ON cowork_notices (user_grn, at DESC);
