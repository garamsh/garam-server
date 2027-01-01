-- DeleteExpiredMessages is the sweep (ADR-0034): an undelivered
-- message older than the window is deleted whole, its row no longer
-- able to suppress a retry — which the window is sized to outlast.
-- Postgres measures the window, as it measures the lease. Storing a
-- message is the queue's one write, so the sweep rides it rather than a
-- clock of the process's own, the shape 000013 set for the other tables
-- with an expiry.
-- name: DeleteExpiredMessages :exec
DELETE FROM messages
WHERE completed_at IS NULL
  AND created_at <= now() - sqlc.arg('retention')::interval;

-- EnqueueMessage stores the message, unless the sender already used the
-- key: the conflicting row is returned unchanged, because garam owns
-- duplicate suppression (ADR-0013). The update assigns the key to
-- itself, which is what makes RETURNING yield that row. Postgres stamps
-- created_at, so the window the sweep measures starts on its clock too.
-- name: EnqueueMessage :one
INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, body_sealed, key_version, author, traceparent, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
ON CONFLICT (sender_grn, idempotency_key) DO UPDATE SET
    idempotency_key = messages.idempotency_key
RETURNING *;

-- MailboxFull reports whether the recipient has a mailbox, which a
-- declared bot alone has, and as many messages wait in it as may.
-- name: MailboxFull :one
SELECT (EXISTS (SELECT 1 FROM placed_bots p WHERE p.id = grn_id(sqlc.arg('recipient_grn')) AND p.grn = sqlc.arg('recipient_grn'))
    AND (SELECT count(*) FROM messages w
         WHERE w.recipient_grn = sqlc.arg('recipient_grn') AND w.completed_at IS NULL) >= sqlc.arg('max_waiting')::bigint)::boolean AS is_full;

-- MessageByKey reads what one sender's key stores: what a durable
-- submission under that key is answered with, whatever its budget now
-- says (ADR-0083).
-- name: MessageByKey :one
SELECT * FROM messages
WHERE sender_grn = sqlc.arg('sender_grn') AND idempotency_key = sqlc.arg('idempotency_key');

-- EnqueueWithinBudget stores a durable submission's message only while
-- its creation instant is inside the budget at the decision instant
-- (ADR-0083), and answers 'admitted' where a row was stored or a
-- concurrent one under the key returned, otherwise why not. The
-- decision instant is clock_timestamp() read once as this statement
-- runs, not now(), which is when the transaction began: the fence's
-- lock wait falls between the two, and a request delayed there is
-- judged when it writes. It also stamps created_at, so retention runs
-- from the decision on the clock that judged it.
-- name: EnqueueWithinBudget :one
WITH decision AS MATERIALIZED (
    SELECT clock_timestamp() AS decided_at
), stored AS (
    INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, body_sealed, key_version, author, traceparent, created_at)
    SELECT sqlc.arg('id')::text, sqlc.arg('recipient_grn')::text, sqlc.arg('sender_grn')::text,
           sqlc.arg('idempotency_key')::text, sqlc.arg('body')::text, sqlc.arg('body_sealed')::bytea,
           sqlc.arg('key_version')::integer, sqlc.arg('author')::text,
           sqlc.narg('traceparent')::text, decision.decided_at
    FROM decision
    WHERE sqlc.arg('created')::timestamptz <= decision.decided_at
      AND sqlc.arg('created')::timestamptz + sqlc.arg('budget')::interval > decision.decided_at
    ON CONFLICT (sender_grn, idempotency_key) DO UPDATE SET
        idempotency_key = messages.idempotency_key
    RETURNING 1
)
SELECT CASE
    WHEN EXISTS (SELECT 1 FROM stored) THEN 'admitted'
    WHEN sqlc.arg('created')::timestamptz > decision.decided_at THEN 'later'
    ELSE 'expired'
END::text AS verdict
FROM decision;

-- ClaimMessage hands one message to one reader: the row it picks is
-- locked for the statement, and a reader that meets a locked row skips
-- to the next rather than waiting behind it. The lease is measured by
-- Postgres, so no instance's clock decides when a claim lapses.
--
-- Handing the message out is the attempt, so the count rises here
-- rather than on a failure nobody reports: a turn that fails is
-- indistinguishable from one that never started (ADR-0018). A message
-- that has spent its attempts is not picked again.
-- name: ClaimMessage :one
UPDATE messages SET
    claim_id         = sqlc.arg('claim_id'),
    claimed_at       = now(),
    claim_expires_at = now() + sqlc.arg('lease')::interval,
    claim_holder     = sqlc.narg('holder'),
    attempts         = messages.attempts + 1
WHERE id = (
    SELECT m.id FROM messages m
    WHERE m.recipient_grn = sqlc.arg('recipient_grn')
      AND m.completed_at IS NULL
      AND m.attempts < sqlc.arg('max_attempts')
      AND (m.claim_expires_at IS NULL OR m.claim_expires_at <= now())
    ORDER BY m.created_at, m.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- RenewClaim extends a live claim's lease, up to a ceiling measured
-- from the moment the claim was taken. The ceiling is the backstop for
-- a completion that never arrives (ADR-0018), so a renewal reaching
-- past it is held at it rather than refused: the claim then lapses on
-- schedule and the message is redelivered. A claim already lapsed,
-- handed on, or completed matches no row.
-- name: RenewClaim :one
UPDATE messages SET
    claim_expires_at = least(now() + sqlc.arg('lease')::interval, claimed_at + sqlc.arg('ceiling')::interval)
WHERE recipient_grn = sqlc.arg('recipient_grn')
  AND claim_id = sqlc.arg('claim_id')
  AND completed_at IS NULL
  AND claim_expires_at > now()
RETURNING *;

-- CompleteMessage is fenced by the claim rather than by the message's
-- state: a reader whose claim was handed on matches no row, and one
-- completing twice keeps the delivery it already reported. The
-- recipient is matched too, so the token is a fence rather than a
-- secret — a claim of another recipient's message completes nothing
-- here even when its identifier is known.
--
-- Completing drops the body (ADR-0034): the row stays so a retry after
-- delivery is still suppressed, and the body, the only large field,
-- goes.
-- name: CompleteMessage :execrows
UPDATE messages SET
    completed_at = coalesce(completed_at, now()),
    body         = NULL,
    body_sealed  = NULL,
    key_version  = 0
WHERE recipient_grn = sqlc.arg('recipient_grn') AND claim_id = sqlc.arg('claim_id');

-- ReleaseClaims lapses the recipient's live claims that holder took,
-- at the database's clock, the one ClaimMessage reads a lease against.
-- A claim another holder took, or none named, is left to its lease.
-- The claim's identifier stays until the next claim replaces it, so a
-- completion under it is still judged by whether the message was
-- handed on.
-- The recipient is announced where there was one, as NotifyMessages
-- does.
-- name: ReleaseClaims :exec
WITH released AS (
    UPDATE messages SET claim_expires_at = now()
    WHERE recipient_grn = sqlc.arg('recipient_grn')
      AND claim_holder = sqlc.arg('holder')
      AND completed_at IS NULL
      AND claim_expires_at > now()
    RETURNING recipient_grn
)
SELECT pg_notify('garam_messages', r.recipient_grn) FROM released r;

-- NotifyMessages tells every process that a message to the recipient may
-- be ready, once its transaction commits. It names the recipient alone.
-- name: NotifyMessages :exec
SELECT pg_notify('garam_messages', sqlc.arg('recipient_grn')::text);

-- WaitingMessages lists the recipient's messages that nobody completed,
-- the oldest first. It claims none, and one that spent its attempts or
-- that another reader holds is among them: a list is no hand-out.
-- name: WaitingMessages :many
SELECT * FROM messages
WHERE recipient_grn = sqlc.arg('recipient_grn')
  AND completed_at IS NULL
  AND EXISTS (SELECT 1 FROM placed_bots p WHERE p.id = grn_id(sqlc.arg('recipient_grn')) AND p.grn = sqlc.arg('recipient_grn'))
  AND (sqlc.narg('after')::timestamptz IS NULL
    OR (created_at, id) > (sqlc.narg('after')::timestamptz, sqlc.arg('after_id')::text))
ORDER BY created_at, id
LIMIT sqlc.arg('max');

-- MessageTo reads one of the recipient's messages, completed or not,
-- where the recipient has a mailbox.
-- name: MessageTo :one
SELECT * FROM messages
WHERE messages.id = sqlc.arg('id') AND recipient_grn = sqlc.arg('recipient_grn')
  AND EXISTS (SELECT 1 FROM placed_bots p WHERE p.id = grn_id(sqlc.arg('recipient_grn')) AND p.grn = sqlc.arg('recipient_grn'));

-- TakeMessage completes a message its recipient read from the list. A
-- completed row names a claim, so one that was never handed out is given
-- claim_id. It drops the body as CompleteMessage does, and taking one
-- that is completed changes nothing.
-- name: TakeMessage :execrows
UPDATE messages SET
    completed_at     = coalesce(completed_at, now()),
    claim_id         = coalesce(messages.claim_id, sqlc.arg('claim_id')::text),
    claimed_at       = coalesce(claimed_at, now()),
    claim_expires_at = coalesce(claim_expires_at, now()),
    body             = NULL,
    body_sealed      = NULL,
    key_version      = 0
WHERE messages.id = sqlc.arg('id') AND recipient_grn = sqlc.arg('recipient_grn')
  AND EXISTS (SELECT 1 FROM placed_bots p WHERE p.id = grn_id(sqlc.arg('recipient_grn')) AND p.grn = sqlc.arg('recipient_grn'));

-- MessageStatus reads how far one sender's message has got (ADR-0055).
-- The sender is matched beside the identifier, so the identifier alone
-- reaches nothing and a message another identity sent is answered like
-- one that is not there.
--
-- The state is decided here rather than in the process, and by the
-- expressions ClaimMessage picks a message with: whether a claim still
-- stands is `now()` against the same lease column Postgres already
-- measures, and the attempt bound is the one the claim filters on,
-- passed from the same configuration. So a message answered `pending`
-- is one that claim would pick and a message answered `exhausted` is
-- one it would skip. The body is not selected: a completed message has
-- none (ADR-0034) and a sender wrote its own.
--
-- No state means expired. The sweep deletes an expired message whole,
-- and a message past the window it has not reached yet is still handed
-- out, so absence is the answer and this query returns no row for it.
-- name: MessageStatus :one
SELECT
    id,
    attempts,
    created_at,
    CASE
        WHEN completed_at IS NOT NULL THEN 'completed'
        WHEN claim_expires_at > now() THEN 'claimed'
        WHEN attempts >= sqlc.arg('max_attempts') THEN 'exhausted'
        ELSE 'pending'
    END::text AS state
FROM messages
WHERE id = sqlc.arg('id') AND sender_grn = sqlc.arg('sender_grn');

-- AdmitExecution runs the bot execution fence (ADR-0080) as the
-- first statement of a protected write's transaction; the row it locks
-- is held until that transaction ends.
-- name: AdmitExecution :one
SELECT bot_execution_admit(
    sqlc.arg('bot_grn'), sqlc.narg('token_hash')::bytea, sqlc.arg('serial'),
    sqlc.arg('not_before')::timestamptz, sqlc.arg('not_after')::timestamptz
)::text;

-- SigningKeys reads every key garam has signed messages with or will,
-- in the order they take over signing (ADR-0101). The rows are few —
-- one per rotation — so which of them signs and which are published is
-- decided over all of them rather than in a predicate.
-- name: SigningKeys :many
SELECT * FROM message_signing_keys
ORDER BY signs_from, created_at, id;

-- DatabaseNow is the instant the keys above are judged against. It is
-- the clock when the statement runs, not now(), which is when the
-- transaction began: under the rotation lock that is before the wait,
-- so a key a replica stored while this one waited would read as not
-- yet begun, and the lead would be short by the wait.
-- name: DatabaseNow :one
SELECT clock_timestamp()::timestamptz;

-- LockSigningKeys serializes rotation across every replica for the
-- rest of the transaction, so two processes that both find a key due
-- create one between them.
-- name: LockSigningKeys :exec
SELECT pg_advisory_xact_lock(hashtext('message_signing_keys'));

-- InsertSigningKey stores a new key that signs from signs_from, which
-- the caller derives from the instant it decided the key was due. Its
-- private half is either sealed into the row or named as a Transit key
-- version (ADR-0104); the table's check refuses both and neither.
-- name: InsertSigningKey :exec
INSERT INTO message_signing_keys (id, public_key, sealed_private_key,
                                  transit_mount, transit_key, transit_version, signs_from)
VALUES (sqlc.arg('id'), sqlc.arg('public_key'), sqlc.narg('sealed_private_key'),
        sqlc.narg('transit_mount'), sqlc.narg('transit_key'), sqlc.narg('transit_version'),
        sqlc.arg('signs_from'));

-- WithdrawSigningKey stops a key signing and removes it from the
-- published set at once. Withdrawing one already withdrawn keeps the
-- instant it was first withdrawn.
-- name: WithdrawSigningKey :one
UPDATE message_signing_keys SET withdrawn_at = coalesce(withdrawn_at, now())
WHERE id = sqlc.arg('id')
RETURNING id;
