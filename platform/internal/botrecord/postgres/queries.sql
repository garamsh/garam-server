-- name: HoldUser :one
SELECT grn FROM users WHERE grn = $1 FOR UPDATE;

-- name: CountPersonalBots :one
SELECT count(*) FROM personal_bots WHERE owner_grn = $1;

-- name: InsertPersonalBot :one
INSERT INTO personal_bots (grn, owner_grn, name, pc, pc_name, display_name, look, ai_engine, ai_model)
VALUES ($1, $2, $3, sqlc.narg('pc'), sqlc.narg('pc_name'), sqlc.narg('display_name'), sqlc.narg('look'),
    sqlc.narg('ai_engine'), sqlc.narg('ai_model'))
RETURNING grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model;

-- name: ListPersonalBots :many
SELECT grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model FROM personal_bots
WHERE owner_grn = $1 ORDER BY created_at, grn LIMIT $2;

-- name: GetPersonalBot :one
SELECT grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model FROM personal_bots WHERE grn = $1;

-- BindPersonalBot answers the owner's bot of this name on this PC, or
-- else gives the PC the oldest record of the name that names none.
-- name: BindPersonalBot :one
UPDATE personal_bots SET pc = sqlc.arg('pc')::text, pc_name = sqlc.narg('pc_name'),
    display_name = sqlc.narg('display_name'), look = sqlc.narg('look'),
    ai_engine = sqlc.narg('ai_engine'), ai_model = sqlc.narg('ai_model')
WHERE grn = (
    SELECT b.grn FROM personal_bots b
    WHERE b.owner_grn = sqlc.arg('owner_grn') AND b.name = sqlc.arg('name')
        AND (b.pc = sqlc.arg('pc')::text OR b.pc IS NULL)
    ORDER BY b.pc IS NULL, b.created_at, b.grn LIMIT 1
)
RETURNING grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model;

-- name: PersonalBotNamesPC :one
SELECT EXISTS (SELECT 1 FROM personal_bots WHERE owner_grn = $1 AND name = $2 AND pc IS NOT NULL);

-- name: DeletePersonalBot :execrows
DELETE FROM personal_bots
WHERE grn = $1 AND owner_grn = $2 AND (pc IS NULL OR pc = sqlc.narg('pc'));

-- name: SwitchOffPersonalBot :one
UPDATE personal_bots SET switched_off_at = coalesce(switched_off_at, now())
WHERE grn = $1 AND owner_grn = $2
RETURNING grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model;

-- name: SwitchOnPersonalBot :one
UPDATE personal_bots SET switched_off_at = NULL
WHERE grn = $1 AND owner_grn = $2
RETURNING grn, owner_grn, name, created_at, switched_off_at, pc, pc_name, display_name, look, ai_engine, ai_model;

-- name: SwitchOffBot :exec
INSERT INTO bot_switch_offs (bot_grn, org_grn) VALUES ($1, $2) ON CONFLICT (bot_grn) DO NOTHING;

-- name: SwitchOnBot :exec
DELETE FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2;

-- name: GetBotSwitchOff :one
SELECT switched_off_at FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2;

-- name: BotSwitchedOff :one
SELECT EXISTS (SELECT 1 FROM bot_switch_offs WHERE bot_grn = $1 AND org_grn = $2)
    OR EXISTS (SELECT 1 FROM personal_bots WHERE grn = $1 AND switched_off_at IS NOT NULL);

-- What an organization's own file has of these tables, a page at a time:
-- each row as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).
-- name: ExportSwitchOffs :many
SELECT s.bot_grn AS key, json_build_object('bot', s.bot_grn, 'switchedOffAt', s.switched_off_at) AS value
FROM bot_switch_offs s
WHERE s.org_grn = @org_grn AND s.bot_grn > @after::text AND (@only::text = '' OR s.bot_grn = @only)
ORDER BY s.bot_grn LIMIT @most;
