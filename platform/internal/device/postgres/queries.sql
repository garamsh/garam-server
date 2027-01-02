-- LockHead holds a person's list for one write: every write of a list's
-- devices takes it first.
-- name: LockHead :one
SELECT list_id, sequence, hash FROM remote_lists WHERE owner_grn = $1 FOR UPDATE;

-- name: GetHead :one
SELECT list_id, sequence, hash FROM remote_lists WHERE owner_grn = $1;

-- name: InsertList :exec
INSERT INTO remote_lists (owner_grn, list_id, sequence, hash) VALUES ($1, $2, 1, $2);

-- name: DeleteList :exec
DELETE FROM remote_lists WHERE owner_grn = $1;

-- name: MoveHead :exec
UPDATE remote_lists SET sequence = $2, hash = $3 WHERE owner_grn = $1;

-- name: InsertEntry :exec
INSERT INTO remote_list_entries (owner_grn, sequence, hash, document, signature) VALUES ($1, $2, $3, $4, $5);

-- name: ListEntries :many
SELECT document, signature FROM remote_list_entries
WHERE owner_grn = $1 AND sequence > @after ORDER BY sequence LIMIT sqlc.narg('most')::int;

-- name: InsertDevice :exec
INSERT INTO remote_devices (owner_grn, device_id, kind, role, identity_key, approval_key, added_sequence)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: RemoveDevice :execrows
UPDATE remote_devices SET removed_sequence = @removed_sequence::bigint, session_id = NULL
WHERE owner_grn = $1 AND device_id = $2 AND removed_sequence IS NULL;

-- name: DeleteKeyDocument :exec
DELETE FROM remote_key_documents WHERE owner_grn = $1 AND device_id = $2;

-- DeleteWaiting deletes what waits for a device and what it sent.
-- name: DeleteWaiting :exec
DELETE FROM remote_envelopes WHERE owner_grn = $1 AND (recipient_id = @device_id OR sender_id = @device_id);

-- name: PutKeyDocument :exec
INSERT INTO remote_key_documents (owner_grn, device_id, sequence, document, signature) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (owner_grn, device_id) DO UPDATE SET sequence = excluded.sequence, document = excluded.document,
    signature = excluded.signature;

-- name: ListDevices :many
SELECT d.device_id, d.kind, d.role, d.identity_key, d.approval_key, k.sequence, k.document, k.signature
FROM remote_devices d
JOIN remote_key_documents k ON k.owner_grn = d.owner_grn AND k.device_id = d.device_id
WHERE d.owner_grn = $1 AND d.removed_sequence IS NULL
ORDER BY d.added_sequence;

-- name: GetDevice :one
SELECT d.device_id, d.kind, d.role, d.identity_key, d.approval_key, k.sequence, k.document, k.signature
FROM remote_devices d
JOIN remote_key_documents k ON k.owner_grn = d.owner_grn AND k.device_id = d.device_id
WHERE d.owner_grn = $1 AND d.device_id = $2 AND d.removed_sequence IS NULL;

-- BeginApproval takes the place of the person's one approval and every
-- part of it. One open under the same ID is left as it is, and nothing
-- is returned.
-- name: BeginApproval :one
INSERT INTO remote_approvals (owner_grn, approval_id, way, adds, expires_at, for_session)
VALUES ($1, $2, $3, sqlc.narg(adds), now() + interval '2 minutes', sqlc.narg(for_session))
ON CONFLICT (owner_grn) DO UPDATE SET approval_id = excluded.approval_id, way = excluded.way,
    adds = excluded.adds, expires_at = excluded.expires_at, for_session = excluded.for_session, listed_offer = NULL, listed_signature = NULL, new_commitment = NULL,
    new_offer = NULL, new_signature = NULL, proof = NULL
WHERE remote_approvals.approval_id <> excluded.approval_id OR remote_approvals.expires_at <= now()
RETURNING *;

-- name: GetOpenApproval :one
SELECT * FROM remote_approvals WHERE owner_grn = $1 AND expires_at > now();

-- name: LockOpenApproval :one
SELECT * FROM remote_approvals WHERE owner_grn = $1 AND approval_id = $2 AND expires_at > now() FOR UPDATE;

-- name: SetApprovalParts :exec
UPDATE remote_approvals SET new_commitment = $2, listed_offer = $3, listed_signature = $4, new_offer = $5,
    new_signature = $6, proof = $7
WHERE owner_grn = $1;

-- name: EndApproval :exec
DELETE FROM remote_approvals WHERE owner_grn = $1 AND approval_id = $2;

-- name: PutLeaving :exec
INSERT INTO remote_leavings (owner_grn, device_id, document, signature, released_at)
VALUES ($1, $2, $3, $4, CASE WHEN @released::boolean THEN now() END)
ON CONFLICT (owner_grn, device_id) DO UPDATE SET document = excluded.document, signature = excluded.signature,
    released_at = COALESCE(remote_leavings.released_at, excluded.released_at);

-- name: ListReleasedLeavings :many
SELECT l.document, l.signature FROM remote_leavings l
JOIN remote_devices d ON d.owner_grn = l.owner_grn AND d.device_id = l.device_id
WHERE l.owner_grn = $1 AND l.released_at IS NOT NULL AND d.removed_sequence IS NULL
ORDER BY l.released_at, l.device_id;

-- GetListedDevice is a listed device, whether or not it left.
-- name: GetListedDevice :one
SELECT device_id, kind, role, identity_key, approval_key FROM remote_devices
WHERE owner_grn = $1 AND device_id = $2 AND removed_sequence IS NULL;

-- GetPresentDevice is a listed device that did not leave.
-- name: GetPresentDevice :one
SELECT d.device_id, d.kind, d.role, d.identity_key, d.approval_key FROM remote_devices d
WHERE d.owner_grn = $1 AND d.device_id = $2 AND d.removed_sequence IS NULL
    AND NOT EXISTS (SELECT 1 FROM remote_leavings l
        WHERE l.owner_grn = d.owner_grn AND l.device_id = d.device_id AND l.released_at IS NOT NULL);

-- Waiting counts what an envelope of a class is bounded by, but for the
-- one the next is to take the place of: the envelopes of its box, which
-- is its recipient's, or of a live one its sender and recipient's, and
-- the bytes of the account's. Kept ones for hosts and for viewers are
-- counted apart. Only a ciphertext that still waits counts.
-- name: CountWaiting :one
SELECT (count(*) FILTER (WHERE e.recipient_id = @recipient_id
        AND (@class::text <> 'live' OR e.sender_id = @sender_id)))::bigint AS in_box,
    COALESCE(sum(octet_length(e.ciphertext)), 0)::bigint AS account_bytes
FROM remote_envelopes e
JOIN remote_devices d ON d.owner_grn = e.owner_grn AND d.device_id = e.recipient_id
WHERE e.owner_grn = @owner_grn AND e.class = @class AND e.ciphertext IS NOT NULL AND e.ends_at > now()
    AND (@class::text = 'live' OR (d.role <> 'viewer') = @host::boolean)
    AND NOT (e.recipient_id = @recipient_id AND e.sender_id = @sender_id AND e.number = @number);

-- name: EndedHeadBytes :one
SELECT COALESCE(sum(octet_length(head)), 0)::bigint AS account_bytes,
    COALESCE(sum(octet_length(head)) FILTER (WHERE sender_id = $2), 0)::bigint AS sender_bytes
FROM remote_envelopes
WHERE owner_grn = $1 AND class = 'kept' AND ends_at <= now();

-- name: LatestNumber :one
SELECT number FROM remote_envelopes
WHERE owner_grn = $1 AND recipient_id = $2 AND sender_id = $3 AND class = 'latest';

-- name: DeleteLatest :exec
DELETE FROM remote_envelopes
WHERE owner_grn = $1 AND recipient_id = $2 AND sender_id = $3 AND class = 'latest';

-- name: PutEnvelope :exec
INSERT INTO remote_envelopes (owner_grn, recipient_id, sender_id, class, number, ends_at, head, signature, ciphertext, woken_at)
VALUES (@owner_grn, @recipient_id, @sender_id, @class, @number, @ends_at, @head, @signature, @ciphertext,
    CASE WHEN @wake::boolean THEN now() END)
ON CONFLICT (owner_grn, recipient_id, sender_id, class, number) DO UPDATE SET ends_at = excluded.ends_at,
    head = excluded.head, signature = excluded.signature, ciphertext = excluded.ciphertext,
    woken_at = excluded.woken_at;

-- ListEnvelopes is a page of what waits for a device, from after a
-- place on: the envelopes whose time is not over, and the heads of kept
-- ones that ended, without a body.
-- name: ListEnvelopes :many
SELECT sender_id, class, number, head, signature,
    (CASE WHEN ends_at IS NULL OR ends_at > now() THEN ciphertext END)::bytea AS ciphertext
FROM remote_envelopes
WHERE owner_grn = @owner_grn AND recipient_id = @recipient_id
    AND (class = 'kept' OR ends_at IS NULL OR ends_at > now())
    AND (sender_id, class, number) > (@after_sender::bytea, @after_class::text, @after_number::bigint)
ORDER BY sender_id, class, number
LIMIT @most;

-- DeleteEndedOf and DropEndedBodiesOf do for one account what the sweep
-- does at its end, so that its bounds count all that it holds.
-- name: DeleteEndedOf :exec
DELETE FROM remote_envelopes WHERE owner_grn = $1 AND class <> 'kept' AND ends_at <= now();

-- name: DropEndedBodiesOf :exec
UPDATE remote_envelopes SET ciphertext = NULL
WHERE owner_grn = $1 AND class = 'kept' AND ciphertext IS NOT NULL AND ends_at <= now();

-- name: GetEnvelopeHead :one
SELECT head FROM remote_envelopes
WHERE owner_grn = $1 AND recipient_id = $2 AND sender_id = $3 AND class = $4 AND number = $5;

-- name: DeleteEnvelope :exec
DELETE FROM remote_envelopes
WHERE owner_grn = $1 AND recipient_id = $2 AND sender_id = $3 AND class = $4 AND number = $5;

-- The sweep holds no list. It takes the rows it can have at once and
-- leaves those another write holds, so that it waits for none.
-- name: SweepEnvelopes :exec
DELETE FROM remote_envelopes
WHERE (owner_grn, recipient_id, sender_id, class, number) IN (
    SELECT e.owner_grn, e.recipient_id, e.sender_id, e.class, e.number FROM remote_envelopes e
    WHERE (e.class <> 'kept' AND e.ends_at <= now()) OR (e.class = 'kept' AND e.ends_at <= now() - interval '30 days')
    FOR UPDATE SKIP LOCKED);

-- name: DropEndedBodies :exec
UPDATE remote_envelopes SET ciphertext = NULL
WHERE (owner_grn, recipient_id, sender_id, class, number) IN (
    SELECT e.owner_grn, e.recipient_id, e.sender_id, e.class, e.number FROM remote_envelopes e
    WHERE e.class = 'kept' AND e.ciphertext IS NOT NULL AND e.ends_at <= now()
    FOR UPDATE SKIP LOCKED);

-- name: SweepApprovals :exec
DELETE FROM remote_approvals WHERE owner_grn IN (
    SELECT a.owner_grn FROM remote_approvals a WHERE a.expires_at <= now() FOR UPDATE SKIP LOCKED);

-- HoldSession holds a person's session against being ended until the
-- transaction does. Whatever a write takes of the person's devices, it
-- takes this first, as ending a session does.
-- name: HoldSession :one
SELECT id FROM sessions WHERE id = @session_id::uuid AND user_grn = @user_grn FOR KEY SHARE;

-- KeepClaim answers the device a session claimed, which is this one where
-- it had claimed none.
-- name: KeepClaim :one
INSERT INTO remote_claims (session_id, owner_grn, device_id) VALUES (@session_id::uuid, $1, $2)
ON CONFLICT (session_id) DO UPDATE SET device_id = remote_claims.device_id
RETURNING device_id;

-- name: ClaimDevice :execrows
UPDATE remote_devices SET session_id = @session_id::uuid
WHERE owner_grn = $1 AND device_id = $2;

-- ClaimedDevice is the device a session claimed, listed still or not: a
-- session claims no other.
-- name: ClaimedDevice :one
SELECT device_id FROM remote_claims WHERE owner_grn = $1 AND session_id = @session_id::uuid;

-- SessionDevice is the listed device a session claimed, unless it left.
-- name: SessionDevice :one
SELECT d.device_id FROM remote_devices d
WHERE d.owner_grn = $1 AND d.session_id = @session_id::uuid AND d.removed_sequence IS NULL
    AND NOT EXISTS (SELECT 1 FROM remote_leavings l
        WHERE l.owner_grn = d.owner_grn AND l.device_id = d.device_id AND l.released_at IS NOT NULL);

-- EndDeviceSession ends the sign-in of every session that claimed a
-- device, and with it every session opened from it.
-- name: EndDeviceSession :exec
DELETE FROM sessions WHERE id IN (
    SELECT coalesce(s.signed_in_from, s.id) FROM remote_claims c
    JOIN sessions s ON s.id = c.session_id
    WHERE c.owner_grn = $1 AND c.device_id = $2);

-- A new stream takes the place of the one before.
-- name: OpenStream :one
INSERT INTO remote_streams (owner_grn, device_id, stream_id, open, heard_at)
VALUES (@owner_grn, @device_id, gen_random_uuid(), true, now())
ON CONFLICT (owner_grn, device_id)
DO UPDATE SET stream_id = EXCLUDED.stream_id, open = true, heard_at = now()
RETURNING stream_id::text;

-- name: BeatStream :execrows
UPDATE remote_streams SET heard_at = now()
WHERE owner_grn = @owner_grn AND device_id = @device_id AND stream_id::text = @stream_id::text AND open;

-- name: CloseStream :exec
UPDATE remote_streams SET open = false, heard_at = now()
WHERE owner_grn = @owner_grn AND device_id = @device_id AND stream_id::text = @stream_id::text;

-- name: ListStreams :many
SELECT device_id, (open AND heard_at > now() - interval '90 seconds')::boolean AS connected, heard_at
FROM remote_streams WHERE owner_grn = @owner_grn;

-- name: ListKeptNumbers :many
SELECT k.sender_id, k.number FROM remote_kept_numbers k
JOIN remote_devices d ON d.owner_grn = k.owner_grn AND d.device_id = k.sender_id AND d.removed_sequence IS NULL
WHERE k.owner_grn = @owner_grn AND k.recipient_id = @recipient_id
    AND NOT EXISTS (SELECT 1 FROM remote_leavings l
        WHERE l.owner_grn = d.owner_grn AND l.device_id = d.device_id AND l.released_at IS NOT NULL)
ORDER BY k.sender_id;

-- What waits without its bytes. The ciphertext is not read: the head
-- signs its hash.
-- name: ListEnvelopeNames :many
SELECT sender_id, class, number,
    (ciphertext IS NULL OR coalesce(ends_at <= now(), false))::boolean AS ended,
    sha256(head)::bytea AS head_hash
FROM remote_envelopes
WHERE owner_grn = @owner_grn AND recipient_id = @recipient_id
    AND (class = 'kept' OR ends_at IS NULL OR ends_at > now())
ORDER BY sender_id, class, number;

-- name: ReadEnvelope :one
SELECT head, signature,
    (CASE WHEN ends_at IS NULL OR ends_at > now() THEN ciphertext END)::bytea AS ciphertext
FROM remote_envelopes
WHERE owner_grn = @owner_grn AND recipient_id = @recipient_id AND sender_id = @sender_id
    AND class = @class AND number = @number
    AND (class = 'kept' OR ends_at IS NULL OR ends_at > now());

-- name: LockPushToken :exec
SELECT pg_advisory_xact_lock(hashtextextended('remote push ' || @token::text, 0));

-- The rows a registration writes: the device's own and whichever holds the
-- token.
-- name: LockPushRows :many
SELECT device_id FROM remote_push_tokens
WHERE (platform = @platform AND token_hash = sha256(convert_to(@token::text, 'UTF8')))
    OR (owner_grn = @owner_grn AND device_id = @device_id)
ORDER BY owner_grn, device_id
FOR UPDATE;

-- A token is one row's: the newest registration of it takes it.
-- name: TakePushToken :exec
UPDATE remote_push_tokens SET token = NULL, token_hash = NULL, registration = gen_random_uuid()
WHERE platform = @platform AND token_hash = sha256(convert_to(@token::text, 'UTF8'))
    AND (owner_grn <> @owner_grn::text OR device_id <> @device_id::bytea);

-- A registration keeps what was asked of the device before it.
-- name: PutPushToken :exec
INSERT INTO remote_push_tokens (owner_grn, device_id, platform, token, token_hash, language, registration)
VALUES (@owner_grn, @device_id, @platform, @token::text, sha256(convert_to(@token::text, 'UTF8')), @language,
    gen_random_uuid())
ON CONFLICT (owner_grn, device_id) DO UPDATE SET platform = excluded.platform, token = excluded.token,
    token_hash = excluded.token_hash, language = excluded.language, registration = excluded.registration;

-- The row stays for what it counts of the pushes.
-- name: DeletePushToken :exec
UPDATE remote_push_tokens SET token = NULL, token_hash = NULL, registration = gen_random_uuid()
WHERE owner_grn = @owner_grn AND device_id = @device_id;

-- name: ForgetPushToken :exec
UPDATE remote_push_tokens SET token = NULL, token_hash = NULL
WHERE owner_grn = @owner_grn AND device_id = @device_id AND registration::text = @registration::text;

-- How many milliseconds are left of the bound between two pushes.
-- name: PushWait :one
SELECT ceil(extract(epoch FROM asked_at + make_interval(secs => @apart_seconds::int) - now()) * 1000)::bigint AS left_ms
FROM remote_push_tokens
WHERE owner_grn = @owner_grn AND device_id = @device_id AND token IS NOT NULL
    AND asked_at > now() - make_interval(secs => @apart_seconds::int);

-- name: StillWaits :one
SELECT EXISTS (SELECT 1 FROM remote_envelopes
    WHERE owner_grn = @owner_grn AND recipient_id = @device_id AND sender_id = ANY(@senders::bytea[])
        AND (class = 'kept' OR ends_at IS NULL OR ends_at > now()));

-- Takes one push of a phone, where a host of its list asks, its session
-- can still be used, no stream of it is open and neither bound is met. One
-- statement, so that two processes take it once.
-- name: ClaimPush :one
UPDATE remote_push_tokens p SET asked_at = now(), day = current_date,
    asked_that_day = CASE WHEN p.day = current_date THEN p.asked_that_day + 1 ELSE 1 END
FROM remote_devices d
JOIN sessions s ON s.id = d.session_id
JOIN users u ON u.grn = d.owner_grn
JOIN remote_devices h ON h.owner_grn = d.owner_grn
WHERE p.owner_grn = @owner_grn AND p.device_id = @device_id
    AND d.owner_grn = p.owner_grn AND d.device_id = p.device_id
    AND d.kind = 'phone'
    AND h.device_id = @from_id AND h.role IN ('host', 'both') AND h.removed_sequence IS NULL
    AND (s.expires_at > now() OR s.refresh_expires_at > now()) AND u.deletion_requested_at IS NULL
    AND p.token IS NOT NULL AND p.platform = ANY(@platforms::text[])
    AND NOT EXISTS (SELECT 1 FROM remote_streams r
        WHERE r.owner_grn = p.owner_grn AND r.device_id = p.device_id AND r.open
            AND r.heard_at > now() - interval '90 seconds')
    AND (p.asked_at IS NULL OR p.asked_at <= now() - make_interval(secs => @apart_seconds::int))
    AND (p.day IS DISTINCT FROM current_date OR p.asked_that_day < @most_a_day::int)
RETURNING p.platform, p.token, p.language, p.registration::text AS registration;

-- A new token ends the one before. How often the phone was read for
-- stays.
-- name: PutReaderToken :one
INSERT INTO remote_reader_tokens (owner_grn, device_id, token_hash, expires_at)
VALUES (@owner_grn, @device_id, @token_hash, now() + make_interval(secs => @lasts_seconds::integer))
ON CONFLICT (owner_grn, device_id) DO UPDATE SET token_hash = excluded.token_hash, expires_at = excluded.expires_at
RETURNING expires_at;

-- Counts one read with a token, where the token has not ended, the
-- session of its phone can still be used and its account is not
-- closing. The count stops one past the bound.
-- name: CountRead :one
UPDATE remote_reader_tokens t SET
    window_at = CASE WHEN t.window_at > now() - interval '1 minute' THEN t.window_at ELSE now() END,
    reads = CASE WHEN t.window_at > now() - interval '1 minute' THEN LEAST(t.reads, @most::integer) + 1 ELSE 1 END
FROM remote_devices d
JOIN sessions s ON s.id = d.session_id
JOIN users u ON u.grn = d.owner_grn
WHERE t.token_hash = @token_hash AND t.expires_at > now()
    AND d.owner_grn = t.owner_grn AND d.device_id = t.device_id
    AND (s.expires_at > now() OR s.refresh_expires_at > now()) AND u.deletion_requested_at IS NULL
RETURNING t.owner_grn, t.device_id, t.reads;

-- What waits for a phone that it was to be woken for, the newest first.
-- name: ListWoken :many
SELECT head, signature, ciphertext FROM remote_envelopes
WHERE owner_grn = @owner_grn AND recipient_id = @device_id AND class = 'kept'
    AND woken_at IS NOT NULL AND ciphertext IS NOT NULL AND ends_at > now()
ORDER BY woken_at DESC, sender_id, number DESC
LIMIT @most;

-- OpenAskStream makes a new stream the one of the session.
-- name: OpenAskStream :one
INSERT INTO remote_asks (owner_grn, target, session_id, stream_id, heard_at)
VALUES (@owner_grn, @session_id::uuid::text, @session_id::uuid, gen_random_uuid(), now())
ON CONFLICT (owner_grn, target)
DO UPDATE SET session_id = excluded.session_id, stream_id = excluded.stream_id, heard_at = now()
RETURNING stream_id::text;

-- name: BeatAskStream :execrows
UPDATE remote_asks SET heard_at = now()
WHERE owner_grn = @owner_grn AND target = @target AND stream_id::text = @stream_id::text;

-- name: CloseAskStream :exec
UPDATE remote_asks SET stream_id = NULL, heard_at = NULL
WHERE owner_grn = @owner_grn AND target = @target AND stream_id::text = @stream_id::text;

-- ListAskStreams answers the sessions that hold one now, each with the
-- listed device it claimed, if any.
-- name: ListAskStreams :many
SELECT a.target, d.device_id FROM remote_asks a
LEFT JOIN remote_devices d ON d.owner_grn = a.owner_grn AND d.session_id = a.session_id AND d.removed_sequence IS NULL
WHERE a.owner_grn = @owner_grn AND a.heard_at > now() - interval '90 seconds';

-- CountAsk counts one request of the target, and none past most in an
-- hour.
-- name: CountAsk :execrows
INSERT INTO remote_asks (owner_grn, target, asked) VALUES (@owner_grn, @target, ARRAY[now()])
ON CONFLICT (owner_grn, target) DO UPDATE
SET asked = ARRAY(SELECT at FROM unnest(remote_asks.asked) AS at WHERE at > now() - interval '1 hour') || now()
WHERE (SELECT count(*) FROM unnest(remote_asks.asked) AS at WHERE at > now() - interval '1 hour') < @most::int;

-- name: NotifyAsk :exec
SELECT pg_notify(@channel::text, @payload::text);
