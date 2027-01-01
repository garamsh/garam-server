-- name: ListOrgServices :many
SELECT name, switched_on, changed_by, changed_at FROM org_services WHERE org_grn = @org_grn;

-- name: ServiceOn :one
-- A service nobody changed is on.
SELECT COALESCE((SELECT switched_on FROM org_services
    WHERE org_grn = @org_grn AND name = @name), true)::boolean;

-- name: SetOrgService :exec
-- A row that says what already holds is not written, and no row is one
-- that says on.
INSERT INTO org_services (org_grn, name, switched_on, changed_by)
SELECT @org_grn::text, @name::text, @switched_on::boolean, @changed_by::text
WHERE NOT @switched_on::boolean
    OR EXISTS (SELECT 1 FROM org_services WHERE org_grn = @org_grn::text AND name = @name::text)
ON CONFLICT (org_grn, name) DO UPDATE
    SET switched_on = excluded.switched_on, changed_by = excluded.changed_by, changed_at = now()
    WHERE org_services.switched_on <> excluded.switched_on;

-- name: ExportOrgServices :many
SELECT name AS key, json_build_object('name', name, 'on', switched_on, 'changedBy', changed_by, 'changedAt', changed_at) AS value
FROM org_services
WHERE org_grn = @org_grn AND name > @after::text
ORDER BY name LIMIT @most;
