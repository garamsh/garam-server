-- name: ListFolders :many
SELECT f.id, f.name, (SELECT count(*) FROM org_documents d WHERE d.folder_id = f.id)::bigint AS documents
FROM org_document_folders f
WHERE f.org_grn = @org_grn
ORDER BY f.name;

-- name: CountTopDocuments :one
SELECT count(*)::bigint FROM org_documents WHERE org_grn = @org_grn AND folder_id IS NULL;

-- name: InsertFolder :one
INSERT INTO org_document_folders (org_grn, name, created_by)
VALUES (@org_grn, @name, @created_by)
RETURNING id, name;

-- name: FolderInOrg :one
SELECT EXISTS (SELECT 1 FROM org_document_folders WHERE org_grn = @org_grn AND id = @id)::boolean AS found;

-- name: ListDocuments :many
-- A page of the summaries, the latest change first, one more than a page
-- long so the store can tell whether another page exists. scope is all,
-- top or folder; the cursor is the changed_at and id of the last row of
-- the page before, null for the first.
SELECT d.id, d.folder_id, d.title, d.description, d.format, d.access, d.author_grn, d.editor_grn,
       d.version, d.created_at, d.changed_at
FROM org_documents d
WHERE d.org_grn = @org_grn
  AND (@scope::text = 'all'
       OR (@scope::text = 'top' AND d.folder_id IS NULL)
       OR (@scope::text = 'folder' AND d.folder_id = sqlc.narg('folder_id')))
  AND (sqlc.narg('after_changed')::timestamptz IS NULL
       OR (d.changed_at, d.id) < (sqlc.narg('after_changed')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY d.changed_at DESC, d.id DESC
LIMIT @max;

-- name: GetDocument :one
SELECT id, folder_id, title, description, format, content, access, author_grn, editor_grn, version, created_at, changed_at
FROM org_documents WHERE org_grn = @org_grn AND id = @id;

-- name: LockDocument :one
SELECT id, folder_id, title, description, format, content, access, author_grn, editor_grn, version, created_at, changed_at
FROM org_documents WHERE org_grn = @org_grn AND id = @id FOR UPDATE;

-- name: InsertDocument :one
INSERT INTO org_documents (org_grn, folder_id, title, description, format, content, access, author_grn, editor_grn)
VALUES (@org_grn, sqlc.narg('folder_id'), @title, @description, @format, @content, @access, @author_grn, @author_grn)
RETURNING id, created_at, changed_at;

-- name: InsertVersion :exec
INSERT INTO org_document_versions (document_id, version, content, kind, editor_grn)
VALUES (@document_id, @version, @content, @kind, @editor_grn);

-- name: VersionContent :one
SELECT content FROM org_document_versions WHERE document_id = @document_id AND version = @version;

-- name: UpdateDocument :one
UPDATE org_documents
SET title = @title, description = @description, content = @content, access = @access,
    folder_id = sqlc.narg('folder_id'), editor_grn = @editor_grn, version = @version, changed_at = now()
WHERE org_grn = @org_grn AND id = @id
RETURNING changed_at;

-- name: MoveOwnDocuments :execrows
-- The documents the author made that are not in the folder yet, filed
-- there; a null folder is the top.
UPDATE org_documents
SET folder_id = sqlc.narg('folder_id')
WHERE org_grn = @org_grn AND author_grn = @author_grn
  AND folder_id IS DISTINCT FROM sqlc.narg('folder_id');
