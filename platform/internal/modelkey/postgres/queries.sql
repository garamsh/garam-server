-- name: PutModelKey :one
-- The key's row, written or replaced; created is true when this wrote
-- it.
INSERT INTO model_keys (org_grn, name, cluster, provider, allowed_models,
    requests_per_minute, tokens_per_day, binding, key_id, sealed,
    created_at, updated_at)
VALUES (@org_grn, @name, @cluster, @provider, @allowed_models,
    @requests_per_minute, @tokens_per_day, @binding, @key_id, @sealed,
    @at, @at)
ON CONFLICT (org_grn, name) DO UPDATE SET
    cluster = EXCLUDED.cluster,
    provider = EXCLUDED.provider,
    allowed_models = EXCLUDED.allowed_models,
    requests_per_minute = EXCLUDED.requests_per_minute,
    tokens_per_day = EXCLUDED.tokens_per_day,
    binding = EXCLUDED.binding,
    key_id = EXCLUDED.key_id,
    sealed = EXCLUDED.sealed,
    updated_at = EXCLUDED.updated_at
RETURNING created_at, updated_at, (xmax = 0) AS created;

-- name: ListModelKeys :many
SELECT org_grn, name, cluster, provider, allowed_models, requests_per_minute,
    tokens_per_day, binding, key_id, created_at, updated_at
FROM model_keys
WHERE org_grn = @org_grn
ORDER BY name;

-- name: GetModelKey :one
SELECT org_grn, name, cluster, provider, allowed_models, requests_per_minute,
    tokens_per_day, binding, key_id, created_at, updated_at
FROM model_keys
WHERE org_grn = @org_grn AND name = @name;

-- name: DeleteModelKey :execrows
DELETE FROM model_keys WHERE org_grn = @org_grn AND name = @name;
