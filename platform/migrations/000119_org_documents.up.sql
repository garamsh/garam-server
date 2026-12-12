-- An organization's documents (ADR-0277): a title, a description and
-- content in md, html, txt or canvas, kept in folders and edited by its
-- members. The model is the desktop hub's (ADR-0219 decision 18,
-- ADR-0228, ADR-0229): every change is a version, and a change written
-- over an earlier version is merged into what others wrote since.
--
-- author_grn and editor_grn are GRNs the store checked when the change
-- was written, not foreign keys, so a member who leaves leaves their
-- documents and their history behind.
CREATE TABLE org_document_folders (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_grn, name)
);

-- access is what the organization's members may do to the document
-- beyond reading it: edit it, or only read it. Its author and the
-- organization's administrators change it. Nobody outside the
-- organization reaches a document.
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

-- Every version of a document, so that a change written over version n
-- is merged against what version n said.
CREATE TABLE org_document_versions (
    document_id uuid NOT NULL REFERENCES org_documents (id) ON DELETE CASCADE,
    version     integer NOT NULL,
    content     text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('create', 'edit')),
    editor_grn  text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, version)
);
