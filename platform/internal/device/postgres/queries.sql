-- LockHead holds a person's list for one write: every write of a list's
-- devices takes it first.
-- name: LockHead :one
SELECT list_id, sequence, hash FROM remote_lists WHERE owner_grn = $1 FOR UPDATE;

-- name: GetHead :one
SELECT list_id, sequence, hash FROM remote_lists WHERE owner_grn = $1;

-- name: InsertList :exec
INSERT INTO remote_lists (owner_grn, list_id, sequence, hash) VALUES ($1, $2, 1, $2);

-- name: DeleteList :exec
DELETE FROM remote_lists WHERE owner_grn = $1;

-- name: MoveHead :exec
UPDATE remote_lists SET sequence = $2, hash = $3 WHERE owner_grn = $1;

-- name: InsertEntry :exec
INSERT INTO remote_list_entries (owner_grn, sequence, hash, document, signature) VALUES ($1, $2, $3, $4, $5);

-- name: ListEntries :many
SELECT document, signature FROM remote_list_entries
WHERE owner_grn = $1 AND sequence > @after ORDER BY sequence LIMIT sqlc.narg('most')::int;

-- name: InsertDevice :exec
INSERT INTO remote_devices (owner_grn, device_id, kind, role, identity_key, approval_key, added_sequence)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: RemoveDevice :execrows
UPDATE remote_devices SET removed_sequence = @removed_sequence::bigint
WHERE owner_grn = $1 AND device_id = $2 AND removed_sequence IS NULL;

-- name: DeleteKeyDocument :exec
DELETE FROM remote_key_documents WHERE owner_grn = $1 AND device_id = $2;

-- name: DeleteWaiting :exec
DELETE FROM remote_envelopes WHERE owner_grn = $1 AND recipient_id = $2;

-- name: PutKeyDocument :exec
INSERT INTO remote_key_documents (owner_grn, device_id, sequence, document, signature) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (owner_grn, device_id) DO UPDATE SET sequence = excluded.sequence, document = excluded.document,
    signature = excluded.signature;

-- name: ListDevices :many
SELECT d.device_id, d.kind, d.role, d.identity_key, d.approval_key, k.sequence, k.document, k.signature
FROM remote_devices d
JOIN remote_key_documents k ON k.owner_grn = d.owner_grn AND k.device_id = d.device_id
WHERE d.owner_grn = $1 AND d.removed_sequence IS NULL
ORDER BY d.added_sequence;

-- name: GetDevice :one
SELECT d.device_id, d.kind, d.role, d.identity_key, d.approval_key, k.sequence, k.document, k.signature
FROM remote_devices d
JOIN remote_key_documents k ON k.owner_grn = d.owner_grn AND k.device_id = d.device_id
WHERE d.owner_grn = $1 AND d.device_id = $2 AND d.removed_sequence IS NULL;
