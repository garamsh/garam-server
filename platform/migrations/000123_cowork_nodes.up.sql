-- An organization's Cowork (ADR-0287): a tree of nodes keyed by path.
-- A node is a drawer, a page, a chat room, a schedule, a to-do, a file or
-- a canvas; every node is a markdown body plus properties. Only a drawer
-- holds children, and a drawer is also a database: drawer holds the
-- fields its children's properties follow, the type and template of a
-- new child and the view it shows as. The two reserved drawers, .trash
-- and .memory, are made with the first node of the organization.
--
-- path is the node's place: its names from the top joined by "/", and
-- parent the path of the drawer holding it, '' at the top. A move
-- rewrites the paths of the node and of everything under it in one
-- transaction; id stays, so versions and files follow the node.
--
-- size is the bytes the row keeps (body, properties, drawer and file);
-- an organization's Cowork is the sum of its nodes' and versions' sizes.
CREATE TABLE cowork_nodes (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    path         text NOT NULL CHECK (char_length(path) BETWEEN 1 AND 1000),
    parent       text NOT NULL,
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    type         text NOT NULL CHECK (type IN ('drawer', 'page', 'chat_room', 'schedule', 'todo', 'file', 'canvas')),
    reserved     text CHECK (reserved IN ('trash', 'memory')),
    body         text NOT NULL DEFAULT '' CHECK (octet_length(body) <= 131072),
    properties   jsonb NOT NULL DEFAULT '{}',
    drawer       jsonb,
    trashed_from text,
    author_grn   text NOT NULL,
    editor_grn   text NOT NULL,
    version      integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    size         bigint NOT NULL CHECK (size >= 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    changed_at   timestamptz NOT NULL DEFAULT now(),
    search       tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, name || ' ' || body)) STORED,
    UNIQUE (org_grn, path),
    CHECK ((type = 'drawer') = (drawer IS NOT NULL)),
    CHECK (reserved IS NULL OR (type = 'drawer' AND parent = ''))
);

CREATE INDEX cowork_nodes_parent_idx ON cowork_nodes (org_grn, parent, name);
CREATE INDEX cowork_nodes_search_idx ON cowork_nodes USING gin (search);

-- Every version of a node: what its body, properties and drawer said and
-- where it stood, so a change written over version n is merged against
-- what version n said, and its history can be read.
CREATE TABLE cowork_node_versions (
    node_id    uuid NOT NULL REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    version    integer NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('create', 'edit', 'move', 'trash', 'restore', 'file')),
    path       text NOT NULL,
    body       text NOT NULL,
    properties jsonb NOT NULL,
    drawer     jsonb,
    editor_grn text NOT NULL,
    size       bigint NOT NULL CHECK (size >= 0),
    at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, version)
);

-- A file node's bytes. Its media type is read from its name.
CREATE TABLE cowork_files (
    node_id    uuid PRIMARY KEY REFERENCES cowork_nodes (id) ON DELETE CASCADE,
    media_type text NOT NULL CHECK (char_length(media_type) BETWEEN 1 AND 127),
    data       bytea NOT NULL CHECK (octet_length(data) <= 8388608)
);
