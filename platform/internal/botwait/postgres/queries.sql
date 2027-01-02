-- name: LockOfBot :exec
-- One request at a time makes a wait of the bot, so that those there are
-- are counted right.
SELECT pg_advisory_xact_lock(hashtextextended('bot_waits ' || @bot_grn::text, 0));

-- name: HoldBot :one
-- Holds that the bot is declared until the transaction ends, so that
-- one deleted meanwhile takes what was made with it.
SELECT d.id FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
WHERE i.org_grn = @org_grn AND d.kind = 'Bot' AND NOT d.tombstoned
  AND d.id = @bot_id AND @bot_grn::text = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
FOR SHARE OF d;

-- name: HoldPlace :exec
-- The message a run of a chat is at and then its turn, both as the
-- deletion of a chat and a stop lock them before the run.
WITH place AS (
    SELECT m.id FROM org_messages m
    WHERE m.id = (SELECT t.message_id FROM bot_runs r JOIN bot_chat_turns t ON t.id = r.turn_id WHERE r.id = @id)
    FOR KEY SHARE
)
SELECT 1 FROM bot_chat_turns t JOIN place p ON p.id = t.message_id
WHERE t.id = (SELECT r.turn_id FROM bot_runs r WHERE r.id = @id)
FOR SHARE OF t;

-- name: HoldRun :one
-- The run of the bot that makes one, held as it stands: where it is at,
-- a chat by the message of its turn, and work given by the name of its
-- conversation.
SELECT r.depth, r.conversation, t.message_id, (r.ended_at IS NULL AND r.stop_at IS NULL)::boolean AS stands
FROM bot_runs r LEFT JOIN bot_chat_turns t ON t.id = r.turn_id
WHERE r.id = @id AND r.org_grn = @org_grn AND r.bot_grn = @bot_grn
FOR SHARE OF r;

-- name: Now :one
SELECT now()::timestamptz;

-- name: OfBot :one
SELECT count(*) FROM bot_waits WHERE bot_grn = @bot_grn AND turn_id IS NULL;

-- name: Exists :one
SELECT EXISTS (SELECT 1 FROM bot_waits WHERE id = @id)::boolean;

-- name: Insert :exec
INSERT INTO bot_waits (id, org_grn, bot_grn, run_id, message_id, at, words, key_version)
VALUES (@id, @org_grn, @bot_grn, @run_id, sqlc.narg('message_id'), @at, @words, @key_version);

-- name: OfConversation :many
-- The waits not yet due of the conversation of a run of the bot, the
-- soonest first: of a chat, those made in any run of it with the same
-- person, and of given work those of the same name.
SELECT w.id, w.org_grn, w.bot_grn, w.at, w.words, w.key_version, w.created_at, m.outside
FROM bot_waits w JOIN bot_runs m ON m.id = w.run_id
WHERE w.org_grn = @org_grn AND w.bot_grn = @bot_grn AND w.turn_id IS NULL AND w.at > now()
  AND (sqlc.narg('id')::uuid IS NULL OR w.id = sqlc.narg('id')::uuid)
  AND (sqlc.narg('after_at')::timestamptz IS NULL OR (w.at, w.id) > (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
  AND EXISTS (
      SELECT 1 FROM bot_runs r
      LEFT JOIN bot_chat_turns t ON t.id = r.turn_id
      LEFT JOIN org_messages asked ON asked.id = t.message_id
      LEFT JOIN org_messages made ON made.id = w.message_id
      WHERE r.id = @run_id AND r.bot_grn = w.bot_grn
        AND CASE WHEN w.message_id IS NULL THEN r.conversation = m.conversation ELSE asked.sender_grn = made.sender_grn END)
ORDER BY w.at, w.id
LIMIT sqlc.narg('most')::integer;

-- name: Delete :execrows
-- One that began meanwhile is not taken back.
DELETE FROM bot_waits WHERE id = @id AND turn_id IS NULL;

-- name: HoldMessagesDue :many
-- The messages that the waits of the bot whose time has come were made
-- at, but one that is being deleted. They are locked before the waits,
-- as a deletion of their chat locks them.
SELECT m.id FROM org_messages m
WHERE m.id IN (SELECT w.message_id FROM bot_waits w WHERE w.bot_grn = @bot_grn AND w.turn_id IS NULL AND w.at <= now())
ORDER BY m.id
FOR KEY SHARE SKIP LOCKED;

-- name: StartDue :exec
-- Makes the turn of each wait of the bot whose time has come, of a chat
-- those at messages. One of a chat answers the message it was made at,
-- and has its place.
WITH due AS (
    SELECT w.id, w.org_grn, w.bot_grn, w.message_id, gen_random_uuid() AS turn FROM bot_waits w
    WHERE w.bot_grn = @bot_grn AND w.turn_id IS NULL AND w.at <= now()
      AND (w.message_id IS NULL OR w.message_id = ANY(@messages::uuid[]))
    ORDER BY w.at, w.id
    FOR UPDATE SKIP LOCKED
), turns AS (
    INSERT INTO bot_chat_turns (id, org_grn, bot_grn, kind, message_id, message_seq)
    SELECT d.turn, d.org_grn, d.bot_grn, 'wait', d.message_id, coalesce(m.seq, 9223372036854775807)
    FROM due d LEFT JOIN org_messages m ON m.id = d.message_id
    RETURNING id
)
UPDATE bot_waits w SET turn_id = d.turn FROM due d JOIN turns t ON t.id = d.turn WHERE w.id = d.id;

-- name: Comes :one
-- Whether one of the bot's is due, or has a turn that no process began.
SELECT EXISTS (
    SELECT 1 FROM bot_waits w LEFT JOIN bot_chat_turns t ON t.id = w.turn_id
    WHERE w.bot_grn = @bot_grn AND w.at <= now() AND (w.turn_id IS NULL OR t.completed_at IS NULL AND t.begun_at IS NULL)
)::boolean;
