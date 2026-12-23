-- name: ResolvesParticipant :one
SELECT (
    EXISTS (SELECT 1 FROM org_members m WHERE m.org_grn = @org_grn AND m.user_grn = @who)
 OR EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = @org_grn AND a.grn = @who)
 OR EXISTS (SELECT 1 FROM registered_bots b WHERE b.org_grn = @org_grn AND b.grn = @who AND b.state = 'active')
 OR EXISTS (SELECT 1 FROM placed_bots p
            WHERE p.org_grn = @org_grn::text AND p.grn = @who AND p.id = grn_id(@who))
)::boolean AS found;

-- name: IsClusterBot :one
-- A bot placed on a cluster of the organization: a live declaration of
-- kind Bot on one of its instances, named `grn:<org>/iam/bot/<id>`.
SELECT EXISTS (
    SELECT 1 FROM placed_bots p
    WHERE p.org_grn = @org_grn::text AND p.grn = @who::text AND p.id = grn_id(@who::text)
)::boolean AS found;

-- name: ListClusterBots :many
-- The bots placed on the organization's instances, with where each
-- runs and what its declaration holds.
SELECT p.id, p.namespace, p.name, p.instance_grn, p.instance_name, d.object
FROM placed_bots p
JOIN bot_declarations d ON d.instance_grn = p.instance_grn AND d.id = p.id
WHERE p.org_grn = @org_grn::text
ORDER BY p.instance_name, p.namespace, p.name, p.id;

-- name: InGroup :one
SELECT EXISTS (
    SELECT 1 FROM groups g JOIN group_members m ON m.group_grn = g.grn
    WHERE g.org_grn = @org_grn AND g.grn = @group_grn AND m.member_grn = @who
)::boolean AS found;

-- name: InsertMessage :one
INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body, replied_to)
VALUES (@org_grn, @sender_grn, @recipient_grn, @to_group, @body, sqlc.narg('replied_to'))
RETURNING id, seq, sent_at;

-- name: InConversation :one
SELECT EXISTS (
    SELECT 1 FROM org_messages m
    WHERE m.org_grn = @org_grn AND m.id = @id AND (
        (@is_group::boolean AND m.to_group AND m.recipient_grn = @peer)
     OR (NOT @is_group::boolean AND NOT m.to_group
         AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me)))
    )
)::boolean AS found;

-- name: LockOrgChat :exec
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

-- name: HasDirectChat :one
SELECT EXISTS (
    SELECT 1 FROM org_messages m
    WHERE m.org_grn = @org_grn AND NOT m.to_group
      AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me))
)::boolean AS found;

-- name: ConversationMessages :many
-- The page is read newest first, one more than a page long, so the store
-- can tell whether an older page exists. before is a seq, 0 for the latest.
SELECT m.id, m.seq, m.sender_grn, m.recipient_grn, m.to_group, m.body, m.replied_to, m.sent_at
FROM org_messages m
WHERE m.org_grn = @org_grn AND (@before::bigint = 0 OR m.seq < @before) AND (
        (@is_group::boolean AND m.to_group AND m.recipient_grn = @peer)
     OR (NOT @is_group::boolean AND NOT m.to_group
         AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me)))
    )
ORDER BY m.seq DESC LIMIT @max;

-- name: ListConversations :many
-- A page of the conversations, the latest first and a group nobody has
-- written in last, after the cursor (cursor_seq, cursor_with); the first
-- page passes the largest seq. A group's unread starts when the reader
-- joined it.
WITH mine AS (
    SELECT g.grn AS with_grn, true AS is_group, m.joined_at AS joined_at
    FROM groups g JOIN group_members m ON m.group_grn = g.grn
    WHERE g.org_grn = @org_grn AND m.member_grn = @me
), direct AS (
    SELECT DISTINCT CASE WHEN sender_grn = @me THEN recipient_grn ELSE sender_grn END AS with_grn,
           false AS is_group, NULL::timestamptz AS joined_at
    FROM org_messages
    WHERE org_grn = @org_grn AND NOT to_group AND (sender_grn = @me OR recipient_grn = @me)
), every AS (
    SELECT with_grn, is_group, joined_at FROM mine UNION ALL SELECT with_grn, is_group, joined_at FROM direct
), convs AS (
    SELECT c.with_grn, c.is_group, c.joined_at,
           (SELECT COALESCE(max(m.seq), 0) FROM org_messages m
            WHERE m.org_grn = @org_grn AND (
                (c.is_group AND m.to_group AND m.recipient_grn = c.with_grn)
             OR (NOT c.is_group AND NOT m.to_group
                 AND ((m.sender_grn = @me AND m.recipient_grn = c.with_grn) OR (m.sender_grn = c.with_grn AND m.recipient_grn = @me)))
            ))::bigint AS last_seq
    FROM every c
)
SELECT c.with_grn::text AS with_grn, c.is_group::boolean AS is_group, c.last_seq::bigint AS last_seq,
       l.id AS last_id, COALESCE(l.sender_grn, '')::text AS last_sender, COALESCE(l.recipient_grn, '')::text AS last_recipient,
       COALESCE(l.to_group, false)::boolean AS last_to_group, COALESCE(l.body, '')::text AS last_body,
       l.replied_to AS last_replied_to, l.sent_at AS last_sent_at,
       (SELECT count(*) FROM org_messages u
        WHERE u.org_grn = @org_grn AND u.sender_grn <> @me AND u.seq > COALESCE(r.read_seq, 0) AND (
            (c.is_group AND u.to_group AND u.recipient_grn = c.with_grn AND u.sent_at >= c.joined_at)
         OR (NOT c.is_group AND NOT u.to_group AND u.sender_grn = c.with_grn AND u.recipient_grn = @me)
        ))::int AS unread
FROM convs c
LEFT JOIN org_messages l ON l.seq = c.last_seq AND l.org_grn = @org_grn
LEFT JOIN org_chat_reads r ON r.org_grn = @org_grn AND r.reader_grn = @me AND r.conversation = c.with_grn
WHERE c.last_seq < @cursor_seq::bigint
   OR (c.last_seq = @cursor_seq::bigint AND @cursor_with::text <> '' AND c.with_grn > @cursor_with::text)
ORDER BY c.last_seq DESC, c.with_grn
LIMIT @max;

-- name: TotalUnread :one
-- How many messages from others the reader has not read, over every
-- conversation: the rule of ListConversations, not limited to a page.
SELECT count(*)::int AS unread FROM org_messages u
LEFT JOIN org_chat_reads r ON r.org_grn = u.org_grn AND r.reader_grn = @me AND r.conversation = (
    CASE WHEN u.to_group THEN u.recipient_grn ELSE u.sender_grn END
)
WHERE u.org_grn = @org_grn AND u.sender_grn <> @me AND u.seq > COALESCE(r.read_seq, 0) AND (
    (u.to_group AND EXISTS (
        SELECT 1 FROM groups g JOIN group_members gm ON gm.group_grn = g.grn
        WHERE g.org_grn = @org_grn AND g.grn = u.recipient_grn AND gm.member_grn = @me AND u.sent_at >= gm.joined_at))
 OR (NOT u.to_group AND u.recipient_grn = @me)
);

-- name: MarkConversationRead :execrows
-- The mark moves to the message the reader was shown, and never back.
-- No row is written when that message is not of the conversation.
INSERT INTO org_chat_reads (org_grn, reader_grn, conversation, read_seq)
SELECT @org_grn, @me, @peer, m.seq
FROM org_messages m
WHERE m.org_grn = @org_grn AND m.id = @up_to AND (
        (@is_group::boolean AND m.to_group AND m.recipient_grn = @peer)
     OR (NOT @is_group::boolean AND NOT m.to_group
         AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me)))
    )
ON CONFLICT (org_grn, reader_grn, conversation)
DO UPDATE SET read_seq = GREATEST(org_chat_reads.read_seq, EXCLUDED.read_seq);

-- name: InsertChatTurn :exec
-- The turn of a message a person posted to a bot placed on a cluster
-- (ADR-0360), written beside the message.
INSERT INTO bot_chat_turns (org_grn, bot_grn, message_id, message_seq, traceparent)
VALUES (@org_grn, @bot_grn, @message_id, @message_seq, sqlc.narg('traceparent'));

-- name: CompleteChatTurn :one
-- Fenced by the claim, as the mailbox's completion is: a cursor whose
-- turn was handed on matches no row, and completing twice keeps the
-- first completion. It answers whether this completion ended a turn
-- nobody answered, which is then answered with a notice.
WITH target AS (
    SELECT c.id, c.completed_at IS NULL AS opening FROM bot_chat_turns c
    WHERE c.bot_grn = @bot_grn AND c.claim_id = @claim_id
    FOR UPDATE
)
UPDATE bot_chat_turns t SET completed_at = coalesce(t.completed_at, now())
FROM target WHERE t.id = target.id
RETURNING t.id, t.org_grn, (target.opening AND t.reply_id IS NULL)::boolean AS unanswered;

-- name: EndChatTurn :one
-- Completes the turn id of the bot now, whatever holds it, answering
-- whether it was still open and unanswered.
WITH target AS (
    SELECT c.id, c.completed_at IS NULL AS opening FROM bot_chat_turns c
    WHERE c.bot_grn = @bot_grn AND c.id = @id
    FOR UPDATE
)
UPDATE bot_chat_turns t SET completed_at = coalesce(t.completed_at, now())
FROM target WHERE t.id = target.id
RETURNING t.id, t.org_grn, (target.opening AND t.reply_id IS NULL)::boolean AS unanswered;

-- name: SpentChatTurns :many
-- The bot's turns that spent their attempts, their last hand-out lapsed
-- and none acknowledged: no poll hands them out again.
SELECT id FROM bot_chat_turns
WHERE bot_grn = @bot_grn AND completed_at IS NULL
  AND attempts >= @max_attempts AND claim_expires_at <= now()
ORDER BY message_seq;

-- name: InsertTurnNotice :one
-- garam's notice, in the bot's name, answering the turn's message where
-- the bot could not: kept as the turn's one answer.
INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, to_group, body, replied_to)
SELECT t.org_grn, t.bot_grn, m.sender_grn, false, @body, t.message_id
FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.id = @id
RETURNING id;

-- name: ReleaseChatTurns :exec
-- Lapses the bot's live claims holder took, so the turn a lost answer
-- carried is the next one handed out.
UPDATE bot_chat_turns SET claim_expires_at = now()
WHERE bot_grn = @bot_grn AND claim_holder = @holder
  AND completed_at IS NULL AND claim_expires_at > now();

-- name: ClaimChatTurn :one
-- Hands the bot's oldest ready turn, in the order the messages
-- committed, to holder, spending one of its attempts, with the message
-- it is. A turn whose message went is gone with it, one that spent its
-- attempts is not picked again, and none is handed to a bot whose
-- declaration went.
UPDATE bot_chat_turns t SET
    claim_id         = @claim_id,
    claim_holder     = @holder,
    claim_expires_at = now() + @lease::interval,
    attempts         = t.attempts + 1
FROM org_messages m
WHERE m.id = t.message_id AND t.id = (
    SELECT r.id FROM bot_chat_turns r
    WHERE r.bot_grn = @bot_grn
      AND r.completed_at IS NULL
      AND r.attempts < @max_attempts
      AND (r.claim_expires_at IS NULL OR r.claim_expires_at <= now())
      -- The bot is still placed on a cluster of the turn's organization.
      AND EXISTS (
          SELECT 1 FROM placed_bots p
          WHERE p.org_grn = r.org_grn AND p.grn = r.bot_grn AND p.id = grn_id(r.bot_grn)
      )
    ORDER BY r.message_seq
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING t.id, t.org_grn, t.message_seq, t.attempts, t.traceparent, m.id AS message_id, m.sender_grn, m.body, m.sent_at;

-- name: ChatContext :one
-- The name of the conversation person has with the bot, drawn the first
-- time it is asked for (ADR-0403), and whether the bot itself answered
-- a turn of theirs before the one at message_seq. It reads from their
-- messages to the bot, which org_messages' indexes find, since a bot's
-- turns are many and most are other people's.
INSERT INTO bot_chat_contexts AS c (org_grn, bot_grn, person_grn)
VALUES (@org_grn, @bot_grn, @person_grn)
ON CONFLICT (org_grn, bot_grn, person_grn) DO UPDATE SET person_grn = EXCLUDED.person_grn
RETURNING c.id, EXISTS (
    SELECT 1 FROM org_messages m JOIN bot_chat_turns t ON t.message_id = m.id
    WHERE m.org_grn = c.org_grn AND m.sender_grn = c.person_grn AND m.recipient_grn = c.bot_grn
      AND m.seq < @message_seq::bigint AND t.bot_grn = c.bot_grn AND t.reply_id IS NOT NULL AND NOT t.reply_is_notice
)::boolean AS continued;

-- name: ChatTurnForReply :one
-- The turn a bot answers, locked for the answer: who the conversation
-- is with, the message answered and the answer already kept, and
-- whether that answer is garam's notice. Only a turn handed out to the
-- bot is answered.
SELECT t.org_grn, m.sender_grn, t.message_id, t.reply_id, t.reply_is_notice, r.sent_at AS reply_sent_at
FROM bot_chat_turns t
JOIN org_messages m ON m.id = t.message_id
LEFT JOIN org_messages r ON r.id = t.reply_id
WHERE t.bot_grn = @bot_grn AND t.id = @id AND t.attempts > 0
FOR UPDATE OF t;

-- name: SetChatTurnReply :exec
-- Keeps the turn's answer, which is_notice tells as garam's notice or
-- the bot's own.
UPDATE bot_chat_turns SET reply_id = @reply_id, reply_is_notice = @is_notice WHERE id = @id;

-- name: UnclaimChatTurn :exec
-- Gives back the hand-out under claim_id as though it never happened,
-- its attempt with it: the turn was not given to the bot.
UPDATE bot_chat_turns SET
    claim_id = NULL, claim_holder = NULL, claim_expires_at = NULL,
    attempts = greatest(attempts - 1, 0)
WHERE bot_grn = @bot_grn AND claim_id = @claim_id AND completed_at IS NULL;

-- name: OrphanedChatTurns :many
-- Open turns whose bot no longer has a live declaration on a cluster of
-- the turn's organization: no poll hands them out, so no poll ends
-- them, oldest first.
SELECT t.id, t.bot_grn FROM bot_chat_turns t
WHERE t.completed_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM placed_bots p
      WHERE p.org_grn = t.org_grn AND p.grn = t.bot_grn AND p.id = grn_id(t.bot_grn)
  )
ORDER BY t.message_seq
LIMIT @max;

-- name: PartyNames :many
-- The names the organization shows for those a conversation is with: a
-- member, a bot or a group.
SELECT w.grn::text AS grn,
       coalesce((SELECT p.name FROM cowork_parties p WHERE p.org_grn = @org_grn::text AND p.grn = w.grn AND p.name <> '' LIMIT 1),
                (SELECT g.name FROM groups g WHERE g.org_grn = @org_grn::text AND g.grn = w.grn),
                '')::text AS name
FROM unnest(@grns::text[]) AS w(grn);

-- name: PartyTeams :many
SELECT m.member_grn, g.grn, g.name
FROM group_members m JOIN groups g ON g.grn = m.group_grn
WHERE g.org_grn = @org_grn::text AND m.member_grn = ANY(@grns::text[])
ORDER BY g.name, g.grn;
