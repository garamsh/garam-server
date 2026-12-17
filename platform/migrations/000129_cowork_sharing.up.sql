-- Sharing, publishing and the shared copy of a personal page
-- (ADR-0299).
--
-- A personal space's Cowork is kept on its owner's PC (ADR-0290).
-- Sharing one of its pages keeps a copy of that page alone here, so its
-- readers see the last content the PC sent while the PC is off. source
-- is the page's node ID on the PC, unique for its owner; version counts
-- the copy's changes, the owner's syncs and a reader's edits alike, and
-- size is what the copy and its comments keep, counted against the
-- owner's limit. The copy goes with its owner.
CREATE TABLE cowork_copies (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_grn  text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    source     text NOT NULL CHECK (char_length(source) BETWEEN 1 AND 100),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    body       text NOT NULL DEFAULT '' CHECK (octet_length(body) <= 131072),
    version    integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    editor_grn text NOT NULL,
    size       bigint NOT NULL DEFAULT 0 CHECK (size >= 0),
    changed_at timestamptz NOT NULL DEFAULT now(),
    synced_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_grn, source)
);

-- Who a page is shared with: an organization's page (node_id) or a
-- personal page's copy (copy_id), never both. A recipient is a person
-- or a registered bot, by GRN; role is comment (read and comment, the
-- default) or edit. A share goes with what it shares.
CREATE TABLE cowork_shares (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    node_id       uuid REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    copy_id       uuid REFERENCES cowork_copies (id) ON DELETE CASCADE,
    recipient_grn text NOT NULL,
    role          text NOT NULL CHECK (role IN ('comment', 'edit')),
    shared_by     text NOT NULL,
    shared_at     timestamptz NOT NULL DEFAULT now(),
    CHECK ((node_id IS NULL) <> (copy_id IS NULL)),
    UNIQUE (node_id, recipient_grn),
    UNIQUE (copy_id, recipient_grn)
);

CREATE INDEX cowork_shares_recipient_idx ON cowork_shares (recipient_grn, shared_at DESC);

-- An organization's page made public: anyone holding token reads it,
-- signed in or not. Unpublishing deletes the row, so the token stops
-- answering; publishing again draws a new one.
CREATE TABLE cowork_publications (
    node_id      uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    token        text NOT NULL UNIQUE CHECK (char_length(token) BETWEEN 16 AND 64),
    published_by text NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now()
);

-- What is said about a shared page, by its readers and its owner, the
-- oldest first. A comment goes with its page; its bytes count against
-- the organization's Cowork or the copy's owner.
CREATE TABLE cowork_comments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    seq        bigint GENERATED ALWAYS AS IDENTITY,
    node_id    uuid REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    copy_id    uuid REFERENCES cowork_copies (id) ON DELETE CASCADE,
    author_grn text NOT NULL,
    body       text NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 8192),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((node_id IS NULL) <> (copy_id IS NULL)),
    UNIQUE (seq)
);

CREATE INDEX cowork_comments_node_idx ON cowork_comments (node_id, seq) WHERE node_id IS NOT NULL;
CREATE INDEX cowork_comments_copy_idx ON cowork_comments (copy_id, seq) WHERE copy_id IS NOT NULL;
