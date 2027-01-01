-- name: BotSwitch :one
SELECT s.switched_on, s.changed_at, s.changed_by, coalesce(u.nickname, '')::text AS changed_by_name
FROM bot_work_settings s LEFT JOIN users u ON u.grn = s.changed_by
WHERE s.org_grn = @org_grn AND s.bot_grn = @bot_grn;

-- name: OrgSwitch :one
SELECT o.bot_work_stopped, o.bot_work_changed_at, o.bot_work_changed_by,
    coalesce(u.nickname, '')::text AS changed_by_name
FROM orgs o LEFT JOIN users u ON u.grn = o.bot_work_changed_by
WHERE o.grn = @org_grn;

-- name: LockOrgSwitch :one
-- Holds the organization's switch as it is until the transaction ends,
-- so that a stop pressed meanwhile waits and then sees what it made.
SELECT bot_work_stopped FROM orgs WHERE grn = @org_grn FOR SHARE;

-- name: LockBotSwitch :one
SELECT switched_on FROM bot_work_settings WHERE org_grn = @org_grn AND bot_grn = @bot_grn;

-- name: LockOrg :one
SELECT bot_work_stopped FROM orgs WHERE grn = @org_grn FOR NO KEY UPDATE;

-- name: SetOrgSwitch :exec
UPDATE orgs SET bot_work_stopped = @stopped, bot_work_changed_at = now(), bot_work_changed_by = sqlc.arg('changed_by')::text
WHERE grn = @org_grn;

-- name: SetBotSwitch :exec
-- No row is on, so turning on a bot that has none writes nothing.
INSERT INTO bot_work_settings (org_grn, bot_grn, switched_on, changed_by)
SELECT @org_grn::text, @bot_grn::text, @switched_on::boolean, sqlc.arg('changed_by')::text
WHERE NOT @switched_on::boolean OR EXISTS (SELECT 1 FROM bot_work_settings WHERE bot_grn = @bot_grn::text)
ON CONFLICT (bot_grn) DO UPDATE SET
    switched_on = excluded.switched_on, changed_by = excluded.changed_by, changed_at = now()
WHERE bot_work_settings.switched_on <> excluded.switched_on;

-- name: BotGuardrail :one
SELECT coalesce(guardrail_grn, '')::text FROM bot_work_settings WHERE org_grn = @org_grn AND bot_grn = @bot_grn;

-- name: KeepBotGuardrail :exec
-- A row made here holds a switch nobody touched, which is on.
INSERT INTO bot_work_settings (org_grn, bot_grn, switched_on, guardrail_grn, changed_at)
VALUES (@org_grn, @bot_grn, true, nullif(@guardrail_grn::text, ''), NULL)
ON CONFLICT (bot_grn) DO UPDATE SET guardrail_grn = excluded.guardrail_grn;

-- name: TryLockChoosing :one
-- Holds the choice of who may give one bot work until the transaction
-- ends, and answers false where another holds it.
SELECT pg_try_advisory_xact_lock(hashtextextended('bot_work_givers ' || @bot_grn::text, 0));
