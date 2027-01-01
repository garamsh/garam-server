-- name: LockOfMaker :exec
-- One request at a time makes one for the maker with the bot, so that
-- those there are are counted right.
SELECT pg_advisory_xact_lock(hashtextextended('bot_automations ' || @bot_grn::text || ' ' || @maker_grn::text, 0));

-- name: HoldBot :one
-- Holds that the bot is declared until the transaction ends, so that
-- one deleted meanwhile takes what was made with it.
SELECT d.id FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
WHERE i.org_grn = @org_grn AND d.kind = 'Bot' AND NOT d.tombstoned
  AND d.id = @bot_id AND @bot_grn::text = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
FOR SHARE OF d;

-- name: OfMaker :one
SELECT count(*) FROM bot_automations WHERE bot_grn = @bot_grn AND maker_grn = @maker_grn;

-- name: Now :one
SELECT now()::timestamptz;

-- name: HoldMakersTurn :one
-- Whether the run of the bot is at a turn that the maker alone wrote with
-- no outside words in it, and was not told to stop. It is held, so that no words of anybody else's
-- come into it until the transaction ends.
SELECT (r.kind = 'chat' AND NOT r.outside AND r.ended_at IS NULL AND r.stop_at IS NULL
    AND (SELECT array_agg(a.who_grn) FROM bot_run_askers a WHERE a.run_id = r.id) = ARRAY[@maker_grn::text])::boolean
FROM bot_runs r WHERE r.id = @id AND r.bot_grn = @bot_grn
FOR SHARE OF r;

-- name: Insert :one
INSERT INTO bot_automations (id, org_grn, bot_grn, maker_grn, every, interval_n, at_time, days, time_zone,
    switched_on, off_because, due_at, words, key_version, drafted_in, drafted_new)
VALUES (@id, @org_grn, @bot_grn, @maker_grn, @every, @interval_n, @at_time, @days, @time_zone,
    @switched_on, @off_because, @due_at, @words, @key_version, sqlc.narg('drafted_in')::uuid, sqlc.narg('drafted_in')::uuid IS NOT NULL)
RETURNING *;

-- name: List :many
-- What of each its viewer reads is for the store to say.
SELECT * FROM bot_automations
WHERE org_grn = @org_grn AND bot_grn = @bot_grn
  AND (@configures::boolean OR maker_grn = @own::text)
  AND (sqlc.narg('before_at')::timestamptz IS NULL OR (created_at, id) < (sqlc.narg('before_at')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.narg('most')::integer;

-- name: Find :one
SELECT * FROM bot_automations WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn;

-- name: FindAnywhere :one
SELECT * FROM bot_automations WHERE id = @id FOR SHARE;

-- name: Lock :one
SELECT * FROM bot_automations WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn FOR UPDATE;

-- name: Update :one
UPDATE bot_automations SET every = @every, interval_n = @interval_n, at_time = @at_time, days = @days, time_zone = @time_zone,
    switched_on = @switched_on, off_because = @off_because, due_at = @due_at, words = @words, key_version = @key_version,
    drafted_in = @drafted_in, drafted_new = @drafted_new, version = version + 1
WHERE id = @id
RETURNING *;

-- name: Delete :exec
DELETE FROM bot_automations WHERE id = @id;

-- name: RecordByAnother :exec
-- Who did it and by which operation are the transaction's setting.
INSERT INTO org_changes (org_grn, kind, item) VALUES (@org_grn, 'bots', @bot_grn::text);

-- name: HoldDraft :one
-- One that a run of the bot made or changed for the maker, who has not
-- turned it on since.
SELECT * FROM bot_automations
WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn AND maker_grn = @maker_grn AND drafted_in IS NOT NULL
FOR UPDATE;

-- name: DraftVersion :one
SELECT version, drafted_in FROM bot_automations
WHERE id = @id AND org_grn = @org_grn AND bot_grn = @bot_grn AND maker_grn = @maker_grn AND drafted_in IS NOT NULL;

-- name: TurnOnDraft :exec
UPDATE bot_automations SET switched_on = true, off_because = NULL, due_at = @due_at,
    drafted_in = NULL, drafted_new = false, version = version + 1
WHERE id = @id;
