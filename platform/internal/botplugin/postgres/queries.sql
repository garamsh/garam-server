-- name: ListPluginReferences :many
SELECT repository
FROM plugin_references
WHERE org_grn = @org_grn
ORDER BY position;

-- name: DeletePluginReferences :exec
DELETE FROM plugin_references
WHERE org_grn = @org_grn;

-- name: InsertPluginReference :exec
INSERT INTO plugin_references (org_grn, repository, position)
VALUES (@org_grn, @repository, @position);

-- name: ListPluginRegistryCredentials :many
SELECT host, sealed
FROM plugin_registry_credentials
WHERE org_grn = @org_grn
ORDER BY host;

-- The host's credential, written or replaced; created is true when
-- this wrote it.
-- name: PutPluginRegistryCredential :one
INSERT INTO plugin_registry_credentials (org_grn, host, sealed)
VALUES (@org_grn, @host, @sealed)
ON CONFLICT (org_grn, host) DO UPDATE
SET sealed = EXCLUDED.sealed, updated_at = now()
RETURNING (xmax = 0) AS created;

-- name: DeletePluginRegistryCredential :execrows
DELETE FROM plugin_registry_credentials
WHERE org_grn = @org_grn AND host = @host;
