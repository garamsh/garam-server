-- name: CreatePreviewSession :exec
INSERT INTO preview_sessions (token_hash, code_hash, code_expires_at, user_grn, org_grn, bot_id, workspace,
                              sandbox, port, expires_at)
VALUES (@token_hash, @code_hash, @code_expires_at, @user_grn, @org_grn, @bot_id, @workspace, @sandbox, @port,
        @expires_at);

-- name: DeleteLapsedPreviewSessions :exec
DELETE FROM preview_sessions WHERE expires_at <= @now;

-- name: RedeemPreviewCode :one
-- A code is taken once, within its minute, at the one host it was
-- answered for; taking it sets the session's token.
UPDATE preview_sessions
SET code_hash = NULL, code_expires_at = NULL, token_hash = @token_hash
WHERE code_hash = @code_hash AND code_expires_at > @now AND expires_at > @now
  AND sandbox = @sandbox AND port = @port
RETURNING user_grn, org_grn, bot_id, workspace, sandbox, port, expires_at;

-- name: PreviewSession :one
SELECT user_grn, org_grn, bot_id, workspace, sandbox, port, expires_at FROM preview_sessions
WHERE token_hash = @token_hash AND code_hash IS NULL AND expires_at > @now
  AND sandbox = @sandbox AND port = @port;

-- name: DeletePreviewSession :exec
DELETE FROM preview_sessions WHERE token_hash = @token_hash;
