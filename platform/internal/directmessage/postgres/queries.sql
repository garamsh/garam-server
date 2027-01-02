-- name: LockSender :exec
-- One sends at a time, so what was sent is counted as it is and one
-- request id is kept once, until the transaction ends.
SELECT pg_advisory_xact_lock(hashtextextended('direct_messages/' || @sender_grn::text, 0));

-- name: ByRequest :one
SELECT * FROM direct_messages WHERE org_grn = @org_grn AND sender_grn = @sender_grn AND request_id = @request_id;

-- name: Other :one
SELECT coalesce(u.nickname, '')::text AS nickname, (u.grn IS NOT NULL)::boolean AS account,
       (m.user_grn IS NOT NULL)::boolean AS member, (m.suspended_at IS NOT NULL)::boolean AS suspended,
       EXISTS (
           SELECT 1 FROM direct_messages d
           WHERE d.org_grn = @org_grn
             AND least(d.sender_grn, d.recipient_grn) = least(@me::text, @other::text)
             AND greatest(d.sender_grn, d.recipient_grn) = greatest(@me::text, @other::text)
       )::boolean AS exchanged
FROM (SELECT) one
LEFT JOIN users u ON u.grn = @other::text
LEFT JOIN org_members m ON m.org_grn = @org_grn AND m.user_grn = @other::text;

-- name: CountLastHour :one
SELECT count(*) FROM direct_messages WHERE sender_grn = @sender_grn AND created_at > clock_timestamp() - interval '1 hour';

-- name: Insert :one
INSERT INTO direct_messages (id, org_grn, sender_grn, recipient_grn, request_id, body_sealed, key_version)
VALUES (@id, @org_grn, @sender_grn, @recipient_grn, @request_id, @body_sealed, @key_version)
RETURNING created_at, outside;

-- name: Conversation :many
SELECT * FROM direct_messages
WHERE org_grn = @org_grn
  AND least(sender_grn, recipient_grn) = least(@me::text, @other::text)
  AND greatest(sender_grn, recipient_grn) = greatest(@me::text, @other::text)
  AND (sqlc.narg('before')::timestamptz IS NULL OR (created_at, id) < (sqlc.narg('before')::timestamptz, sqlc.narg('before_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max;

-- name: MailByRequest :one
SELECT recipient_grn, mail_id FROM direct_message_mail
WHERE org_grn = @org_grn AND sender_grn = @sender_grn AND request_id = @request_id;

-- name: InsertMail :exec
INSERT INTO direct_message_mail (org_grn, sender_grn, request_id, recipient_grn, mail_id)
VALUES (@org_grn, @sender_grn, @request_id, @recipient_grn, @mail_id);

-- name: AddInboxRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
VALUES (@owner_grn, @org_grn::text, 'mail', @link, 'direct', @of_id::uuid);

-- name: SettleInboxRows :exec
-- An answer is done with the rows of its conversation.
UPDATE inbox_rows SET done_at = now()
WHERE owner_grn = @owner_grn AND org_grn = @org_grn::text AND link = @link AND of_type = 'direct'
  AND done_at IS NULL;

-- name: Received :many
-- The messages of ids that were sent to me.
SELECT * FROM direct_messages WHERE org_grn = @org_grn AND recipient_grn = @me AND id = ANY(@ids::uuid[]);

-- name: Latest :many
-- When the caller and each other one last wrote to one another.
SELECT CASE WHEN sender_grn = @me::text THEN recipient_grn ELSE sender_grn END::text AS other_grn,
       max(created_at)::timestamptz AS at
FROM direct_messages
WHERE org_grn = @org_grn AND (sender_grn = @me OR recipient_grn = @me)
GROUP BY 1;
