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
