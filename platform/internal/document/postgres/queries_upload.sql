-- The files kept as pieces in the store of objects, and their uploads
-- (ADR-0385). A file's row is locked before its pieces' are.

-- name: LockFilesOf :one
-- Serializes what takes an organization's room for files, until the end
-- of the transaction.
SELECT grn FROM orgs WHERE grn = @org_grn FOR NO KEY UPDATE;

-- name: FilesUsage :one
-- What an organization's files take, and when the first of what is
-- deleted may be gone from the store.
SELECT coalesce((SELECT sum(b.size) FROM cowork_blobs b WHERE b.org_grn = @org_grn AND b.state = 'finished'), 0)::bigint AS used,
       coalesce((SELECT sum(b.size) FROM cowork_blobs b WHERE b.org_grn = @org_grn AND b.state = 'uploading'), 0)::bigint AS reserved,
       coalesce((SELECT sum(d.size) FROM cowork_object_deletions d WHERE d.org_grn = @org_grn), 0)::bigint AS returning,
       (SELECT min(d.due_from + CASE WHEN d.of_page THEN make_interval(secs => @keep_seconds::double precision) ELSE interval '0' END)
        FROM cowork_object_deletions d WHERE d.org_grn = @org_grn)::timestamptz AS returns_at;

-- name: OpenUploads :one
-- How many uploads one has unfinished, and the room they reserve.
SELECT count(*)::integer AS open, coalesce(sum(size), 0)::bigint AS reserved FROM cowork_blobs
WHERE org_grn = @org_grn AND started_by = @started_by AND state = 'uploading' AND expires_at > now();

-- name: InsertBlob :one
INSERT INTO cowork_blobs (id, org_grn, page_id, under_id, replaces, over_version, size, started_by, expires_at, key_version, file_key, name)
VALUES (@id, @org_grn, @page_id, sqlc.narg('under_id'), @replaces, @over_version, @size, @started_by,
        now() + make_interval(secs => @lasts_seconds::double precision), @key_version, @file_key, @name)
RETURNING expires_at;

-- name: GetStartedBlob :one
-- A file of who started its upload, however long ago it finished.
SELECT * FROM cowork_blobs
WHERE org_grn = @org_grn AND id = @id AND started_by = @started_by AND (state = 'finished' OR expires_at > now());

-- name: LockUpload :one
SELECT * FROM cowork_blobs
WHERE org_grn = @org_grn AND id = @id AND started_by = @started_by AND (state = 'finished' OR expires_at > now())
FOR UPDATE;

-- name: ListPieces :many
SELECT number, object_id, size, state FROM cowork_blob_pieces WHERE blob_id = @blob_id ORDER BY number;

-- name: LockPiece :one
SELECT object_id, state, (writing_until > clock_timestamp())::boolean AS under_way, writing_until FROM cowork_blob_pieces
WHERE blob_id = @blob_id AND number = @number FOR UPDATE;

-- name: InsertPiece :one
INSERT INTO cowork_blob_pieces (blob_id, number, org_grn, object_id, size, state, writing_until)
VALUES (@blob_id, @number, @org_grn, @object_id, @size, 'writing', clock_timestamp() + make_interval(secs => @hold_seconds::double precision))
RETURNING attempt;

-- name: TakePiece :one
-- Begins to send a piece again. The row names the object before until
-- that is deleted.
UPDATE cowork_blob_pieces
SET state = 'writing', attempt = attempt + 1, writing_until = clock_timestamp() + make_interval(secs => @hold_seconds::double precision)
WHERE blob_id = @blob_id AND number = @number
RETURNING attempt;

-- name: NamePieceObject :execrows
-- Names the object a piece is about to be stored in, the one before
-- being gone.
UPDATE cowork_blob_pieces
SET object_id = @object_id, writing_until = clock_timestamp() + make_interval(secs => @hold_seconds::double precision)
WHERE blob_id = @blob_id AND number = @number AND attempt = @attempt AND state = 'writing';

-- name: ReleasePiece :exec
-- Lets a piece that no call is storing be sent again at once.
UPDATE cowork_blob_pieces SET writing_until = clock_timestamp()
WHERE blob_id = @blob_id AND number = @number AND attempt = @attempt AND state = 'writing';

-- name: KeepPiece :execrows
UPDATE cowork_blob_pieces SET state = 'kept'
WHERE blob_id = @blob_id AND number = @number AND attempt = @attempt AND state = 'writing';

-- name: ExtendUpload :execrows
-- An upload lapses a while after its last piece.
UPDATE cowork_blobs SET expires_at = now() + make_interval(secs => @lasts_seconds::double precision)
WHERE id = @id AND state = 'uploading';

-- name: FinishBlob :exec
UPDATE cowork_blobs
SET state = 'finished', key_version = @key_version, file_key = @file_key, name = @name, media_type = @media_type
WHERE id = @id;

-- name: FinishPieces :exec
UPDATE cowork_blob_pieces SET state = 'finished' WHERE blob_id = @blob_id;

-- name: SetNodeFile :exec
UPDATE cowork_nodes SET file_id = @file_id WHERE id = @id;

-- name: DeleteNodeFile :exec
DELETE FROM cowork_files WHERE node_id = @node_id;

-- name: NodeFile :one
-- What the file of a page is, read after the page's row was locked: the
-- lock's own read may have begun before the file was replaced.
SELECT coalesce(f.media_type, '')::text AS media_type, f.media_type_sealed, coalesce(f.key_version, 0)::integer AS file_key_version,
       coalesce(octet_length(f.data_sealed), octet_length(f.data), 0)::integer AS file_bytes,
       coalesce(n.outside, true)::boolean AS outside,
       n.file_id, coalesce(b.key_version, 0)::integer AS blob_key_version, b.name AS blob_name, b.media_type AS blob_type,
       coalesce(b.size, 0)::bigint AS blob_size
FROM cowork_nodes n LEFT JOIN cowork_files f ON f.node_id = n.id LEFT JOIN cowork_blobs b ON b.id = n.file_id
WHERE n.id = @id;

-- name: GetBlob :one
SELECT * FROM cowork_blobs WHERE org_grn = @org_grn AND id = @id;

-- name: CancelUpload :execrows
-- Of anyone's where started_by is not set.
DELETE FROM cowork_blobs
WHERE org_grn = @org_grn AND id = @id AND (sqlc.narg('started_by')::text IS NULL OR started_by = sqlc.narg('started_by')::text)
  AND state = 'uploading' AND expires_at > now();

-- name: ClearLapsedUploads :many
-- Deletes uploads that lapsed, past those another process holds.
DELETE FROM cowork_blobs WHERE id IN (
    SELECT b.id FROM cowork_blobs b WHERE b.state = 'uploading' AND b.expires_at <= now()
    ORDER BY b.expires_at LIMIT @max FOR UPDATE SKIP LOCKED)
RETURNING id;

-- name: DueObjects :many
-- Objects to delete from the store now, past one of them: of one
-- organization where org_grn is set.
SELECT object_id, due_from FROM cowork_object_deletions
WHERE due_from <= now() - CASE WHEN of_page THEN make_interval(secs => @keep_seconds::double precision) ELSE interval '0' END
  AND (sqlc.narg('org_grn')::text IS NULL OR org_grn = sqlc.narg('org_grn')::text)
  AND (due_from, object_id) > (@after_due::timestamptz, @after_id::uuid)
ORDER BY due_from, object_id LIMIT @max;

-- name: ObjectsDeleted :exec
DELETE FROM cowork_object_deletions WHERE object_id = ANY(@ids::uuid[]);

-- name: VersionFile :one
-- The file of the version a page stood at, read off the first version
-- kept at it or after: a new file is a version no later change takes in.
SELECT file_id FROM cowork_node_versions WHERE node_id = @node_id AND version >= @version ORDER BY version LIMIT 1;

-- name: UnknownObjects :many
-- Which of some objects of the store no row names.
SELECT o.id::uuid AS object_id FROM unnest(@ids::uuid[]) AS o (id)
WHERE NOT EXISTS (SELECT 1 FROM cowork_blob_pieces p WHERE p.object_id = o.id)
  AND NOT EXISTS (SELECT 1 FROM cowork_object_deletions d WHERE d.object_id = o.id);
