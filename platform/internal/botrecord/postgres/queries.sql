-- name: HoldUser :one
SELECT grn FROM users WHERE grn = $1 FOR UPDATE;

-- name: CountPersonalBots :one
SELECT count(*) FROM personal_bots WHERE owner_grn = $1;

-- name: InsertPersonalBot :one
INSERT INTO personal_bots (grn, owner_grn, name) VALUES ($1, $2, $3)
RETURNING grn, owner_grn, name, created_at, switched_off_at;

-- name: ListPersonalBots :many
SELECT grn, owner_grn, name, created_at, switched_off_at FROM personal_bots
WHERE owner_grn = $1 ORDER BY created_at, grn LIMIT $2;

-- name: GetPersonalBot :one
SELECT grn, owner_grn, name, created_at, switched_off_at FROM personal_bots WHERE grn = $1;

-- name: DeletePersonalBot :execrows
DELETE FROM personal_bots WHERE grn = $1 AND owner_grn = $2;

-- name: SwitchOffPersonalBot :one
UPDATE personal_bots SET switched_off_at = coalesce(switched_off_at, now())
WHERE grn = $1 AND owner_grn = $2
RETURNING grn, owner_grn, name, created_at, switched_off_at;

-- name: SwitchOnPersonalBot :one
UPDATE personal_bots SET switched_off_at = NULL
WHERE grn = $1 AND owner_grn = $2
RETURNING grn, owner_grn, name, created_at, switched_off_at;

-- name: SwitchOffBot :exec
INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2) ON CONFLICT (bot_grn) DO NOTHING;

-- name: SwitchOnBot :exec
DELETE FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2;

-- name: GetBotSwitchOff :one
SELECT switched_off_at FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2;

-- name: BotSwitchedOff :one
SELECT EXISTS (SELECT 1 FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2)
    OR EXISTS (SELECT 1 FROM personal_bots WHERE grn = $1 AND switched_off_at IS NOT NULL);
