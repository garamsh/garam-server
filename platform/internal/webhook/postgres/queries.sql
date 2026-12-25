-- HoldPerson has what counts a person's webhooks and requests run one
-- after the other.
-- name: HoldPerson :exec
SELECT pg_advisory_xact_lock(hashtextextended('webhooks of ' || @owner_grn::text, 0));

-- name: HoldBot :one
SELECT grn FROM personal_bots WHERE grn = $1 AND owner_grn = $2 FOR KEY SHARE;

-- name: CountWebhooks :one
SELECT count(*) FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn WHERE b.owner_grn = $1;

-- name: MoveWebhook :one
UPDATE webhooks w SET bot_grn = @bot_grn FROM personal_bots b
WHERE b.grn = w.bot_grn AND b.owner_grn = @owner_grn AND w.automation = @automation
RETURNING w.id, w.created_at;

-- name: InsertWebhook :one
INSERT INTO webhooks (id, bot_grn, automation, secret_sealed, key_version)
VALUES ($1, $2, $3, $4, $5) RETURNING created_at;

-- name: ListWebhooks :many
SELECT w.id, w.automation, w.bot_grn, w.created_at FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn
WHERE b.owner_grn = @owner_grn AND b.pc = @pc::text ORDER BY w.created_at, w.id;

-- name: LockWebhook :one
SELECT w.id FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn
WHERE b.owner_grn = @owner_grn AND w.automation = @automation FOR UPDATE OF w;

-- name: ReplaceSecret :exec
UPDATE webhooks SET secret_sealed = $2, key_version = $3 WHERE id = $1;

-- name: DeleteRequests :exec
DELETE FROM webhook_requests WHERE webhook_id = $1;

-- name: DeleteWebhook :exec
DELETE FROM webhooks w USING personal_bots b
WHERE b.grn = w.bot_grn AND b.owner_grn = @owner_grn AND w.automation = @automation;

-- name: GetReceiver :one
SELECT w.secret_sealed, w.key_version, b.owner_grn,
    (b.switched_off_at IS NOT NULL OR u.deletion_requested_at IS NOT NULL)::boolean AS closed
FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn JOIN users u ON u.grn = b.owner_grn
WHERE w.id = $1;

-- HoldReceiver is GetReceiver with the secret held as it is.
-- name: HoldReceiver :one
SELECT w.secret_sealed, w.key_version, b.owner_grn,
    (b.switched_off_at IS NOT NULL OR u.deletion_requested_at IS NOT NULL)::boolean AS closed
FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn JOIN users u ON u.grn = b.owner_grn
WHERE w.id = $1 FOR SHARE OF w;

-- name: RequestCame :one
SELECT EXISTS (SELECT 1 FROM webhook_requests WHERE webhook_id = $1 AND signature = $2);

-- name: CountWaiting :one
SELECT count(*) FROM webhook_requests WHERE webhook_id = $1 AND body_sealed IS NOT NULL;

-- name: CountSince :one
SELECT count(*), coalesce(extract(epoch FROM now() - min(r.received_at)), 0)::float8 AS oldest_seconds
FROM webhook_requests r JOIN webhooks w ON w.id = r.webhook_id JOIN personal_bots b ON b.grn = w.bot_grn
WHERE b.owner_grn = @owner_grn AND r.received_at > now() - @within::interval;

-- name: InsertRequest :exec
INSERT INTO webhook_requests (id, webhook_id, signature, event_sealed, body_sealed, key_version, cut)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListWaiting :many
SELECT DISTINCT ON (w.created_at, w.id) r.id, r.webhook_id, w.automation, r.received_at, r.event_sealed, r.body_sealed, r.key_version, r.cut
FROM webhook_requests r JOIN webhooks w ON w.id = r.webhook_id JOIN personal_bots b ON b.grn = w.bot_grn
WHERE b.owner_grn = @owner_grn AND b.pc = @pc::text AND r.body_sealed IS NOT NULL
ORDER BY w.created_at, w.id, r.received_at, r.id;

-- name: TakeRequest :exec
UPDATE webhook_requests r SET body_sealed = NULL, event_sealed = NULL
FROM webhooks w JOIN personal_bots b ON b.grn = w.bot_grn
WHERE r.id = @id AND w.id = r.webhook_id AND b.owner_grn = @owner_grn;

-- name: EmptyRequest :exec
UPDATE webhook_requests SET body_sealed = NULL, event_sealed = NULL WHERE id = $1;

-- name: ForgetRequests :exec
UPDATE webhook_requests SET body_sealed = NULL, event_sealed = NULL
WHERE body_sealed IS NOT NULL AND received_at <= now() - @kept::interval;

-- name: RequestWaits :one
-- Whether a request waits for a bot the PC of the runner says it has.
SELECT EXISTS (
    SELECT 1 FROM webhook_requests r
    JOIN webhooks w ON w.id = r.webhook_id
    JOIN personal_bots b ON b.grn = w.bot_grn AND b.owner_grn = @owner_grn
    JOIN presence_states p ON p.participant_grn = w.bot_grn AND p.runner = @runner
    WHERE r.body_sealed IS NOT NULL);
