-- A PC silent past the time a row is kept for starts from nothing, so
-- what it says next brings none of its rows back.
-- name: ForgetSilentPC :exec
DELETE FROM bot_work_pcs WHERE session_id = @session_id AND heard_at <= @heard_before;

-- The update holds the PC until the transaction ends.
-- name: HoldPC :one
INSERT INTO bot_work_pcs (session_id, owner_grn, revision, heard_at)
VALUES (@session_id, @owner_grn, 0, @now)
ON CONFLICT (session_id) DO UPDATE SET heard_at = greatest(bot_work_pcs.heard_at, excluded.heard_at)
RETURNING revision;

-- name: SetPCRevision :exec
UPDATE bot_work_pcs SET revision = @revision WHERE session_id = @session_id;

-- name: HearPC :exec
UPDATE bot_work_pcs SET heard_at = greatest(heard_at, @now::timestamptz) WHERE session_id = @session_id AND heard_at > @heard_after;

-- A bot is held against its deletion until the names it was given are
-- seen by it.
-- name: OwnedPersonalBots :many
SELECT grn FROM personal_bots WHERE owner_grn = @owner_grn AND grn = ANY(@bots::text[])
ORDER BY grn FOR SHARE;

-- name: OwnedRegisteredBots :many
SELECT grn FROM registered_bots
WHERE owner_grn = @owner_grn AND grn = ANY(@bots::text[]) AND state <> 'ended'
ORDER BY grn FOR SHARE;

-- A read holds no bot.
-- name: PersonalBotsOf :many
SELECT grn FROM personal_bots WHERE owner_grn = @owner_grn AND grn = ANY(@bots::text[]);

-- name: RegisteredBotsOf :many
SELECT grn FROM registered_bots
WHERE owner_grn = @owner_grn AND grn = ANY(@bots::text[]) AND state <> 'ended';

-- name: ForgetEndedOfPC :exec
DELETE FROM bot_work_names WHERE session_id = @session_id AND ended_taken_at <= @taken_before;

-- name: HeldName :one
SELECT row_id, started_at, ended_at, ended_taken_at FROM bot_work_names
WHERE session_id = @session_id AND entry_id = @entry_id;

-- name: KeepName :exec
INSERT INTO bot_work_names (row_id, session_id, entry_id, owner_grn, bot_grn, state,
    started_at, ended_at, ended_taken_at, key_version, name_sealed)
VALUES (@row_id, @session_id, @entry_id, @owner_grn, @bot_grn, @state,
    @started_at, @ended_at, @ended_taken_at, @key_version, @name_sealed)
ON CONFLICT (session_id, entry_id) DO UPDATE SET bot_grn = excluded.bot_grn, state = excluded.state,
    started_at = excluded.started_at, ended_at = excluded.ended_at, ended_taken_at = excluded.ended_taken_at,
    key_version = excluded.key_version, name_sealed = excluded.name_sealed;

-- name: RemoveNames :exec
DELETE FROM bot_work_names WHERE session_id = @session_id AND entry_id = ANY(@entry_ids::text[]);

-- name: RemoveOtherNames :exec
DELETE FROM bot_work_names WHERE session_id = @session_id AND NOT entry_id = ANY(@entry_ids::text[]);

-- The running ones first, then the latest ended.
-- name: CapNames :exec
DELETE FROM bot_work_names WHERE row_id IN (
    SELECT n.row_id FROM bot_work_names n WHERE n.session_id = @session_id
    ORDER BY n.ended_taken_at DESC NULLS FIRST, n.started_at DESC, n.row_id
    OFFSET @kept::bigint
);

-- name: MyNames :many
SELECT n.row_id, n.entry_id, n.bot_grn, n.state, n.started_at, n.ended_at, n.key_version, n.name_sealed
FROM bot_work_names n JOIN bot_work_pcs p ON p.session_id = n.session_id
WHERE n.owner_grn = @owner_grn
  AND (sqlc.narg('bot_grn')::text IS NULL OR n.bot_grn = sqlc.narg('bot_grn'))
  AND p.heard_at > @heard_after
  AND (n.ended_taken_at IS NULL AND p.heard_at > @running_after OR n.ended_taken_at > @taken_after)
ORDER BY n.ended_at DESC NULLS FIRST, n.started_at DESC, n.row_id;

-- name: ForgetSilentPCs :exec
DELETE FROM bot_work_pcs WHERE heard_at <= @heard_before;

-- name: ForgetEnded :exec
DELETE FROM bot_work_names WHERE ended_taken_at <= @taken_before;
