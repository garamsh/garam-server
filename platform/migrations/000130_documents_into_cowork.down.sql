-- The way down puts back the tables of ADR-0277, empty: the documents
-- and folders that moved stay in Cowork as its pages and drawers.
CREATE TABLE org_document_folders (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_grn, name)
);

CREATE TABLE org_documents (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    folder_id   uuid REFERENCES org_document_folders (id) ON DELETE SET NULL,
    title       text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    format      text NOT NULL CHECK (format IN ('md', 'html', 'txt', 'canvas')),
    content     text NOT NULL CHECK (octet_length(content) <= 131072),
    access      text NOT NULL DEFAULT 'edit' CHECK (access IN ('edit', 'view')),
    author_grn  text NOT NULL,
    editor_grn  text NOT NULL,
    version     integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at  timestamptz NOT NULL DEFAULT now(),
    changed_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX org_documents_org_idx ON org_documents (org_grn, changed_at DESC, id);
CREATE INDEX org_documents_folder_idx ON org_documents (folder_id);

CREATE TABLE org_document_versions (
    document_id uuid NOT NULL REFERENCES org_documents (id) ON DELETE CASCADE,
    version     integer NOT NULL,
    content     text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('create', 'edit')),
    editor_grn  text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, version)
);
