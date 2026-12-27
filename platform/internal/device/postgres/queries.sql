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
UPDATE remote_devices SET removed_sequence = @removed_sequence::bigint, session_id = NULL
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

-- BeginApproval takes the place of the person's one approval and every
-- part of it.
-- name: BeginApproval :one
INSERT INTO remote_approvals (owner_grn, approval_id, way, expires_at)
VALUES ($1, $2, $3, now() + interval '2 minutes')
ON CONFLICT (owner_grn) DO UPDATE SET approval_id = excluded.approval_id, way = excluded.way,
    expires_at = excluded.expires_at, listed_offer = NULL, listed_signature = NULL, new_commitment = NULL,
    new_offer = NULL, new_signature = NULL, proof = NULL
RETURNING *;

-- name: GetOpenApproval :one
SELECT * FROM remote_approvals WHERE owner_grn = $1 AND expires_at > now();

-- name: LockOpenApproval :one
SELECT * FROM remote_approvals WHERE owner_grn = $1 AND approval_id = $2 AND expires_at > now() FOR UPDATE;

-- name: SetApprovalParts :exec
UPDATE remote_approvals SET new_commitment = $2, listed_offer = $3, listed_signature = $4, new_offer = $5,
    new_signature = $6, proof = $7
WHERE owner_grn = $1;

-- name: EndApproval :exec
DELETE FROM remote_approvals WHERE owner_grn = $1 AND approval_id = $2;

-- name: PutLeaving :exec
INSERT INTO remote_leavings (owner_grn, device_id, document, signature, released_at)
VALUES ($1, $2, $3, $4, CASE WHEN @released::boolean THEN now() END)
ON CONFLICT (owner_grn, device_id) DO UPDATE SET document = excluded.document, signature = excluded.signature,
    released_at = COALESCE(remote_leavings.released_at, excluded.released_at);

-- name: ListReleasedLeavings :many
SELECT l.document, l.signature FROM remote_leavings l
JOIN remote_devices d ON d.owner_grn = l.owner_grn AND d.device_id = l.device_id
WHERE l.owner_grn = $1 AND l.released_at IS NOT NULL AND d.removed_sequence IS NULL
ORDER BY l.released_at, l.device_id;

-- name: UnclaimSession :exec
UPDATE remote_devices SET session_id = NULL
WHERE owner_grn = $1 AND session_id = @session_id::uuid;

-- name: ClaimDevice :execrows
UPDATE remote_devices SET session_id = @session_id::uuid
WHERE remote_devices.owner_grn = $1 AND remote_devices.device_id = $2
    AND EXISTS (SELECT 1 FROM sessions WHERE sessions.id = @session_id::uuid AND sessions.user_grn = $1);
