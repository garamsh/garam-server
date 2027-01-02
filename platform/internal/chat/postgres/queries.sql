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
SELECT p.id, p.namespace, p.name, p.instance_grn, p.instance_name, d.object, d.object_sealed, d.key_version, l.look
FROM placed_bots p
JOIN bot_declarations d ON d.instance_grn = p.instance_grn AND d.id = p.id
LEFT JOIN bot_looks l ON l.grn = p.grn
WHERE p.org_grn = @org_grn::text
ORDER BY p.instance_name, p.namespace, p.name, p.id;

-- name: InGroup :one
SELECT EXISTS (
    SELECT 1 FROM groups g JOIN group_members m ON m.group_grn = g.grn
    WHERE g.org_grn = @org_grn AND g.grn = @group_grn AND m.member_grn = @who
)::boolean AS found;

-- name: InsertMessage :one
INSERT INTO org_messages (id, org_grn, sender_grn, recipient_grn, to_group, body, body_sealed, key_version, replied_to, request_id, failure, failure_alone)
VALUES (@id, @org_grn, @sender_grn, @recipient_grn, @to_group, @body, @body_sealed, @key_version, sqlc.narg('replied_to'), sqlc.narg('request_id'),
        sqlc.narg('failure'), @failure_alone)
RETURNING seq, sent_at;

-- name: RequestedMessage :one
-- The message the sender has already sent the recipient under the name.
SELECT id, body, body_sealed, key_version, replied_to, sent_at FROM org_messages
WHERE org_grn = @org_grn AND sender_grn = @sender_grn AND recipient_grn = @recipient_grn
  AND to_group = @to_group AND request_id = @request_id::text;

-- name: InConversation :one
SELECT EXISTS (
    SELECT 1 FROM org_messages m
    WHERE m.org_grn = @org_grn AND m.id = @id AND (
        (@is_group::boolean AND m.to_group AND m.recipient_grn = @peer)
     OR (NOT @is_group::boolean AND NOT m.to_group
         AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me)))
    )
)::boolean AS found;

-- name: HoldBriefly :exec
-- Has a lock that is not had soon refuse, so that what one organization
-- holds keeps no other waiting.
SELECT set_config('lock_timeout', '2s', true);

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
-- quoted_sender is empty where a message replies to none that is kept.
SELECT m.id, m.seq, m.sender_grn, m.recipient_grn, m.to_group, m.body, m.body_sealed, m.key_version, m.replied_to, m.sent_at,
       COALESCE(m.failure, '')::text AS failure, m.failure_alone,
       CASE WHEN m.sender_grn = @me THEN COALESCE(m.request_id, '') ELSE '' END::text AS request_id,
       COALESCE(q.sender_grn, '')::text AS quoted_sender, COALESCE(q.recipient_grn, '')::text AS quoted_recipient,
       COALESCE(q.body, '')::text AS quoted_body, q.body_sealed AS quoted_sealed, COALESCE(q.key_version, 0)::integer AS quoted_version,
       COALESCE((SELECT k.id::text FROM bot_chat_cards k WHERE k.answer_message_id = m.id), '')::text AS card_id,
       COALESCE((SELECT t.automation_id::text FROM bot_chat_turns t WHERE t.message_id = m.id AND t.kind = 'automation'), '')::text AS automation_id
FROM org_messages m
LEFT JOIN org_messages q ON q.id = m.replied_to AND q.org_grn = m.org_grn
WHERE m.org_grn = @org_grn AND (@before::bigint = 0 OR m.seq < @before) AND (
        (@is_group::boolean AND m.to_group AND m.recipient_grn = @peer)
     OR (NOT @is_group::boolean AND NOT m.to_group
         AND ((m.sender_grn = @me AND m.recipient_grn = @peer) OR (m.sender_grn = @peer AND m.recipient_grn = @me)))
    )
ORDER BY m.seq DESC LIMIT @max;

-- name: MessagesBehind :many
-- The messages ids and, behind each, the one it replies to and so on,
-- up to and with the first of another sender, at most length of them.
WITH RECURSIVE behind AS (
    SELECT m.id, m.sender_grn, m.replied_to, true AS goes_on, 1 AS place
    FROM org_messages m
    WHERE m.org_grn = @org_grn AND m.id = ANY(@ids::uuid[])
    UNION
    SELECT q.id, q.sender_grn, q.replied_to, q.sender_grn = b.sender_grn, b.place + 1
    FROM behind b
    JOIN org_messages q ON q.id = b.replied_to AND q.org_grn = @org_grn
    WHERE b.goes_on AND b.place < @length::int
)
SELECT m.id, m.sender_grn, m.recipient_grn, m.body, m.body_sealed, m.key_version, m.replied_to
FROM org_messages m WHERE m.id IN (SELECT b.id FROM behind b);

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
       l.body_sealed AS last_sealed, COALESCE(l.key_version, 0)::integer AS last_version,
       l.replied_to AS last_replied_to, l.sent_at AS last_sent_at,
       COALESCE(l.failure, '')::text AS last_failure, COALESCE(l.failure_alone, false)::boolean AS last_failure_alone,
       CASE WHEN l.sender_grn = @me THEN COALESCE(l.request_id, '') ELSE '' END::text AS last_request_id,
       s.id AS settings_id, COALESCE(s.name, '')::text AS name, s.name_sealed, COALESCE(s.key_version, 0)::integer AS name_version,
       COALESCE(s.archived, false)::boolean AS archived,
       (SELECT count(*) FROM org_messages u
        WHERE u.org_grn = @org_grn AND u.sender_grn <> @me AND u.seq > COALESCE(r.read_seq, 0) AND (
            (c.is_group AND u.to_group AND u.recipient_grn = c.with_grn AND u.sent_at >= c.joined_at)
         OR (NOT c.is_group AND NOT u.to_group AND u.sender_grn = c.with_grn AND u.recipient_grn = @me)
        ))::int AS unread
FROM convs c
LEFT JOIN org_messages l ON l.seq = c.last_seq AND l.org_grn = @org_grn
LEFT JOIN org_chat_reads r ON r.org_grn = @org_grn AND r.reader_grn = @me AND r.conversation = c.with_grn
LEFT JOIN org_chat_settings s ON s.org_grn = @org_grn AND s.owner_grn = @me AND s.conversation = c.with_grn
WHERE c.last_seq < @cursor_seq::bigint
   OR (c.last_seq = @cursor_seq::bigint AND @cursor_with::text <> '' AND c.with_grn > @cursor_with::text)
ORDER BY c.last_seq DESC, c.with_grn
LIMIT @max;

-- name: TotalUnread :one
-- How many messages from others the reader has not read, over every
-- conversation they have not archived: the rule of ListConversations,
-- not limited to a page.
SELECT count(*)::int AS unread FROM org_messages u
LEFT JOIN org_chat_reads r ON r.org_grn = u.org_grn AND r.reader_grn = @me AND r.conversation = (
    CASE WHEN u.to_group THEN u.recipient_grn ELSE u.sender_grn END
)
WHERE u.org_grn = @org_grn AND u.sender_grn <> @me AND u.seq > COALESCE(r.read_seq, 0)
  AND NOT EXISTS (
      SELECT 1 FROM org_chat_settings s
      WHERE s.org_grn = u.org_grn AND s.owner_grn = @me AND s.archived
        AND s.conversation = (CASE WHEN u.to_group THEN u.recipient_grn ELSE u.sender_grn END)
  )
  AND (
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

-- name: InsertAutomationTurn :exec
-- The turn of an automation that came due, of the message its maker's
-- chat shows it by.
INSERT INTO bot_chat_turns (org_grn, bot_grn, kind, automation_id, message_id, message_seq)
VALUES (@org_grn, @bot_grn, 'automation', @automation_id, @message_id, @message_seq);

-- name: AutomationTurnWaits :one
-- Whether a turn of an automation waits for the bot to begin it.
SELECT EXISTS (
    SELECT 1 FROM bot_chat_turns
    WHERE bot_grn = @bot_grn AND kind = 'automation' AND completed_at IS NULL AND begun_at IS NULL
)::boolean;

-- name: ClaimWaitTurn :one
-- Hands the turn of the wait that came due first, since before, and did
-- not begin, but none of passed, spending one of its attempts.
-- sender_grn is '' where the wait was made in no chat.
WITH claimed AS (
    UPDATE bot_chat_turns t SET
        claim_id = @claim_id, claim_holder = @holder, claim_expires_at = now() + @lease::interval, attempts = t.attempts + 1
    WHERE t.id = (
        SELECT r.id FROM bot_chat_turns r JOIN bot_waits d ON d.turn_id = r.id
        WHERE r.bot_grn = @bot_grn AND r.kind = 'wait' AND r.id <> ALL (@passed::uuid[]) AND r.completed_at IS NULL AND r.stopped_at IS NULL
          AND r.begun_at IS NULL AND r.attempts < @max_attempts
          AND (r.claim_expires_at IS NULL OR r.claim_expires_at <= now())
          AND d.at <= now() - @waited::interval
          AND EXISTS (SELECT 1 FROM placed_bots p
              WHERE p.org_grn = r.org_grn AND p.grn = r.bot_grn AND p.id = grn_id(r.bot_grn))
        ORDER BY d.at, r.id
        LIMIT 1
        FOR UPDATE OF r SKIP LOCKED
    )
    RETURNING t.id, t.org_grn, t.attempts, t.message_id, t.message_seq
)
SELECT c.id, c.org_grn, c.attempts, c.message_id, c.message_seq, w.at, w.created_at,
    coalesce(m.sender_grn, '')::text AS sender_grn
FROM claimed c JOIN bot_waits w ON w.turn_id = c.id
LEFT JOIN org_messages m ON m.id = c.message_id;

-- name: ChatMarked :one
-- Whether outside words came into a run of the person's conversation
-- with the bot.
SELECT EXISTS (
    SELECT 1 FROM org_messages m
    JOIN bot_chat_turns t ON t.message_id = m.id
    JOIN bot_runs r ON r.turn_id = t.id
    WHERE m.org_grn = @org_grn AND m.sender_grn = @person_grn AND m.recipient_grn = @bot_grn AND r.outside
)::boolean;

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
RETURNING t.id, t.org_grn, (target.opening AND t.kind IN ('chat', 'automation') AND t.reply_id IS NULL AND t.stopped_at IS NULL)::boolean AS unanswered;

-- name: HoldChatTurn :exec
-- Locks the turn before its run is written, the order every other way a
-- turn ends takes the two in.
SELECT 1 FROM bot_chat_turns WHERE bot_grn = @bot_grn AND id = @id FOR UPDATE;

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
RETURNING t.id, t.org_grn, (target.opening AND t.kind IN ('chat', 'automation') AND t.reply_id IS NULL AND t.stopped_at IS NULL)::boolean AS unanswered;

-- name: SpentChatTurns :many
-- The bot's turns that spent their attempts, their last hand-out lapsed
-- and none acknowledged: no poll hands them out again. An automation's
-- that began is not handed out again either. The bot's process polls
-- between its turns, so one that is not done as it polls was cut off.
SELECT id FROM bot_chat_turns
WHERE bot_grn = @bot_grn AND kind IN ('chat', 'automation') AND completed_at IS NULL AND stopped_at IS NULL
  AND (begun_at IS NOT NULL OR attempts >= @max_attempts AND claim_expires_at <= now())
ORDER BY message_seq;

-- name: ChatTurnAsked :one
-- The message the turn id is, and who wrote it.
SELECT t.message_id, m.sender_grn
FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.id = @id;

-- name: ReleaseChatTurns :exec
-- Lapses the bot's live claims holder took, so the turn a lost answer
-- carried is the next one handed out. The bot is announced where there
-- was one, as NotifyChatTurns does.
WITH released AS (
    UPDATE bot_chat_turns SET claim_expires_at = now()
    WHERE bot_grn = @bot_grn AND claim_holder = @holder
      AND completed_at IS NULL AND claim_expires_at > now()
    RETURNING bot_grn
)
SELECT pg_notify('garam_bot_chat_turns', r.bot_grn) FROM released r;

-- name: NotifyChatTurns :exec
-- Tells every process that a turn of the bot may be ready, once its
-- transaction commits. It names the bot alone.
SELECT pg_notify('garam_bot_chat_turns', @bot_grn::text);

-- name: ClaimChatTurn :one
-- Hands the bot's oldest ready turn, in the order the messages
-- committed, to holder, spending one of its attempts, with the message
-- it is. A turn whose message went is gone with it, one that spent its
-- attempts is not picked again, and none is handed to a bot whose
-- declaration went. An automation's goes once it waited so long, and not
-- again once the bot began on it.
UPDATE bot_chat_turns t SET
    claim_id         = @claim_id,
    claim_holder     = @holder,
    claim_expires_at = now() + @lease::interval,
    attempts         = t.attempts + 1
FROM org_messages m
LEFT JOIN org_messages q ON q.id = m.replied_to AND q.org_grn = m.org_grn
WHERE m.id = t.message_id AND t.id = (
    SELECT r.id FROM bot_chat_turns r
    WHERE r.bot_grn = @bot_grn
      AND r.kind = @kind::text
      AND (@waited::interval = interval '0' OR r.created_at <= now() - @waited::interval)
      AND r.begun_at IS NULL
      AND r.completed_at IS NULL
      AND r.stopped_at IS NULL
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
RETURNING t.id, t.org_grn, t.message_seq, t.attempts, t.traceparent, m.id AS message_id, m.sender_grn, m.recipient_grn,
    m.body, m.body_sealed, m.key_version, m.sent_at, m.replied_to,
    COALESCE(q.sender_grn, '')::text AS quoted_sender, COALESCE(q.recipient_grn, '')::text AS quoted_recipient,
    COALESCE(q.body, '')::text AS quoted_body, q.body_sealed AS quoted_sealed, COALESCE(q.key_version, 0)::integer AS quoted_version;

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
SELECT t.org_grn, m.sender_grn, t.message_id, t.reply_id, t.reply_is_notice, r.sent_at AS reply_sent_at,
    t.claim_id,
    COALESCE(t.stopped_at + @grace::interval <= now(), false)::boolean AS stop_lapsed
FROM bot_chat_turns t
JOIN org_messages m ON m.id = t.message_id
LEFT JOIN org_messages r ON r.id = t.reply_id
WHERE t.bot_grn = @bot_grn AND t.id = @id AND t.attempts > 0
FOR UPDATE OF t;

-- name: SetChatTurnReply :exec
-- Keeps the turn's answer, which is_notice tells as garam's notice or
-- the bot's own. It completes the turn: one that has its answer is not
-- handed out again, though the bot polls no more to acknowledge it.
UPDATE bot_chat_turns SET reply_id = @reply_id, reply_is_notice = @is_notice, completed_at = coalesce(completed_at, now())
WHERE id = @id;

-- name: UnclaimChatTurn :one
-- Gives back the hand-out under claim_id as though it never happened,
-- its attempt with it: the turn was not given to the bot.
UPDATE bot_chat_turns SET
    claim_id = NULL, claim_holder = NULL, claim_expires_at = NULL,
    attempts = greatest(attempts - 1, 0)
WHERE bot_grn = @bot_grn AND claim_id = @claim_id AND completed_at IS NULL
RETURNING id;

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
-- member, a bot or a group. gone is a bot it no longer has, whose name
-- is the one its deleted declaration or ended registration held.
SELECT w.grn::text AS grn,
       coalesce((SELECT p.name FROM cowork_parties p WHERE p.org_grn = @org_grn::text AND p.grn = w.grn AND p.name <> '' LIMIT 1),
                (SELECT g.name FROM groups g WHERE g.org_grn = @org_grn::text AND g.grn = w.grn),
                (SELECT d.name FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
                 WHERE i.org_grn = @org_grn::text AND d.kind = 'Bot' AND d.tombstoned
                   AND w.grn = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
                 ORDER BY d.updated_at DESC LIMIT 1),
                '')::text AS name,
       (starts_with(w.grn, 'grn:' || grn_id(@org_grn::text) || '/iam/bot/')
        AND NOT EXISTS (SELECT 1 FROM bots a WHERE a.org_grn = @org_grn::text AND a.grn = w.grn)
        AND NOT EXISTS (SELECT 1 FROM registered_bots b
                        WHERE b.org_grn = @org_grn::text AND b.grn = w.grn AND b.state = 'active')
        AND NOT EXISTS (SELECT 1 FROM placed_bots p WHERE p.org_grn = @org_grn::text AND p.grn = w.grn)
       )::boolean AS gone
FROM unnest(@grns::text[]) AS w(grn);

-- name: PartyTeams :many
SELECT m.member_grn, g.grn, g.name
FROM group_members m JOIN groups g ON g.grn = m.group_grn
WHERE g.org_grn = @org_grn::text AND m.member_grn = ANY(@grns::text[])
ORDER BY g.name, g.grn;

-- name: UnarchiveChat :exec
-- A message a person or a bot writes takes the chat out of the archive
-- of whichever of the two had put it there (ADR-0413).
UPDATE org_chat_settings SET archived = false
WHERE org_grn = @org_grn AND archived
  AND ((owner_grn = @sender AND conversation = @recipient) OR (owner_grn = @recipient AND conversation = @sender));

-- name: KeepChatSettings :one
-- A NULL argument leaves that setting as it is.
INSERT INTO org_chat_settings AS s (org_grn, owner_grn, conversation, archived, suggest_off)
VALUES (@org_grn, @owner_grn, @conversation, COALESCE(sqlc.narg('archived')::boolean, false),
        COALESCE(sqlc.narg('suggest_off')::boolean, false))
ON CONFLICT (org_grn, owner_grn, conversation)
DO UPDATE SET archived = COALESCE(sqlc.narg('archived')::boolean, s.archived),
              suggest_off = COALESCE(sqlc.narg('suggest_off')::boolean, s.suggest_off)
RETURNING s.id;

-- name: NameChat :exec
UPDATE org_chat_settings SET name = @name, name_sealed = @name_sealed, key_version = @key_version WHERE id = @id;

-- name: ChatSuggests :one
-- On until the person turned it off.
SELECT NOT EXISTS (
    SELECT 1 FROM org_chat_settings
    WHERE org_grn = @org_grn AND owner_grn = @owner_grn AND conversation = @conversation AND suggest_off
) AS suggests;

-- name: LockChatTurns :many
-- The turns the person gave the bot, locked before the organization's
-- chat, the order a reply takes them in: a claim in flight is waited
-- for and no later one takes them.
SELECT t.id FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.org_grn = @org_grn AND t.bot_grn = @bot_grn AND m.sender_grn = @person_grn
ORDER BY t.message_seq
FOR UPDATE OF t;

-- name: LockLateChatTurns :many
-- The turns of LockChatTurns again, with those posted since, and an
-- error where another transaction holds one.
SELECT t.id FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.org_grn = @org_grn AND t.bot_grn = @bot_grn AND m.sender_grn = @person_grn
FOR UPDATE OF t NOWAIT;

-- name: DeleteDirectChat :execrows
-- Every message between the two; their turns go with them.
DELETE FROM org_messages
WHERE org_grn = @org_grn AND NOT to_group
  AND ((sender_grn = @me AND recipient_grn = @peer) OR (sender_grn = @peer AND recipient_grn = @me));

-- Every bot a person has something kept with, by organization.
-- name: ListChatsWithBots :many
WITH chats AS (
    SELECT org_grn, CASE WHEN sender_grn = @person_grn THEN recipient_grn ELSE sender_grn END AS with_grn
    FROM org_messages WHERE NOT to_group AND (sender_grn = @person_grn OR recipient_grn = @person_grn)
    UNION SELECT org_grn, bot_grn FROM bot_chat_contexts WHERE person_grn = @person_grn
    UNION SELECT org_grn, conversation FROM org_chat_reads WHERE reader_grn = @person_grn
    UNION SELECT org_grn, reader_grn FROM org_chat_reads WHERE conversation = @person_grn
    UNION SELECT org_grn, conversation FROM org_chat_settings WHERE owner_grn = @person_grn
)
SELECT org_grn, with_grn::text AS bot_grn FROM chats
WHERE split_part(with_grn, '/', 2) = 'iam' AND split_part(with_grn, '/', 3) = 'bot'
ORDER BY org_grn, with_grn;

-- name: DeleteChatMarks :exec
-- What each of the two had read of the other.
DELETE FROM org_chat_reads
WHERE org_grn = @org_grn
  AND ((reader_grn = @me AND conversation = @peer) OR (reader_grn = @peer AND conversation = @me));

-- name: DeleteChatSettings :exec
DELETE FROM org_chat_settings
WHERE org_grn = @org_grn AND owner_grn = @owner_grn AND conversation = @conversation AND NOT suggest_off;

-- name: ResetChatSettings :exec
-- What is left of a deleted chat's settings is that its suggestions are
-- stopped (ADR-0423).
UPDATE org_chat_settings
SET name = '', name_sealed = NULL, key_version = 0, archived = false
WHERE org_grn = @org_grn AND owner_grn = @owner_grn AND conversation = @conversation;

-- name: ForgetChatContext :exec
-- Moves the name of the person's conversation with the bot to those its
-- process has to forget, so the next turn draws another.
WITH gone AS (
    DELETE FROM bot_chat_contexts c
    WHERE c.org_grn = @org_grn AND c.bot_grn = @bot_grn AND c.person_grn = @person_grn
    RETURNING c.id AS context_id, c.org_grn AS of_org, c.bot_grn AS of_bot
)
INSERT INTO bot_chat_forgets (context_id, org_grn, bot_grn)
SELECT context_id, of_org, of_bot FROM gone;

-- name: ListChatForgets :many
-- The bot's names still to forget, the oldest first, after the cursor.
SELECT context_id, seq FROM bot_chat_forgets
WHERE bot_grn = @bot_grn AND seq > @after
ORDER BY seq
LIMIT @max;

-- name: DeleteChatForget :exec
DELETE FROM bot_chat_forgets WHERE bot_grn = @bot_grn AND context_id = @context_id;

-- name: DropOrphanedChatForgets :exec
-- A bot the organization no longer places on a cluster asks for
-- nothing, so the names kept for it are dropped.
DELETE FROM bot_chat_forgets f
WHERE NOT EXISTS (
    SELECT 1 FROM placed_bots p WHERE p.org_grn = f.org_grn AND p.grn = f.bot_grn
);

-- name: DropOrphanedTaskConversations :exec
-- The names kept over tasks for a bot that is no longer placed go as
-- those it was to forget do.
DELETE FROM bot_task_conversations c
WHERE NOT EXISTS (
    SELECT 1 FROM placed_bots p WHERE p.org_grn = c.org_grn AND p.grn = c.bot_grn
);

-- name: ForgetGoneTaskConversations :exec
-- A name given to a run as its task was being deleted can be kept after
-- the task is gone. bot_runs has no key to the task, and a lock on it
-- would be taken in the other order from a turn's.
WITH gone AS (
    DELETE FROM bot_task_conversations c
    WHERE NOT EXISTS (SELECT 1 FROM tasks t WHERE t.org_grn = c.org_grn AND t.id = c.task_id)
    RETURNING c.org_grn, c.bot_grn, c.conversation
)
INSERT INTO bot_chat_forgets (context_id, org_grn, bot_grn)
SELECT g.conversation, g.org_grn, g.bot_grn FROM gone g
ON CONFLICT (context_id) DO NOTHING;

-- name: LockWorkTurn :one
-- The bot's turn a work is reported for, locked so that its reports are
-- kept one at a time and its chat is not deleted meanwhile, with the
-- name of the conversation its words are sealed for.
SELECT c.org_grn, c.claim_id, x.id AS conversation,
    (c.completed_at IS NOT NULL)::boolean AS completed,
    COALESCE(c.watched_until > now(), false)::boolean AS watched,
    (c.stopped_at IS NOT NULL)::boolean AS stopped,
    COALESCE(c.stopped_at + @grace::interval <= now(), false)::boolean AS stop_lapsed
FROM bot_chat_turns c
JOIN org_messages m ON m.id = c.message_id
JOIN bot_chat_contexts x ON x.org_grn = c.org_grn AND x.bot_grn = c.bot_grn AND x.person_grn = m.sender_grn
WHERE c.id = @id AND c.bot_grn = @bot_grn
FOR NO KEY UPDATE OF c;

-- name: DeleteStaleWork :exec
-- A turn handed out again begins its work anew; its steps go with it.
DELETE FROM bot_chat_works WHERE turn_id = @turn_id AND claim_id <> @claim_id;

-- name: EnsureWork :exec
INSERT INTO bot_chat_works (turn_id, claim_id) VALUES (@turn_id, @claim_id)
ON CONFLICT (turn_id) DO NOTHING;

-- name: UpdateWork :exec
-- A NULL argument leaves that member as it is.
UPDATE bot_chat_works SET
    name        = coalesce(sqlc.narg('name'), name),
    key_version = coalesce(sqlc.narg('key_version'), key_version),
    news_at     = coalesce(sqlc.narg('news_at'), news_at),
    done        = coalesce(sqlc.narg('done'), done),
    total       = coalesce(sqlc.narg('total'), total),
    failed      = coalesce(sqlc.narg('failed'), failed),
    step_count  = step_count + @added_steps
WHERE turn_id = @turn_id;

-- name: LockStep :one
SELECT key_version, words, output, output_size, output_at, cut_at, cut_bytes, dropped, ended_at
FROM bot_chat_steps WHERE turn_id = @turn_id AND step_id = @step_id
FOR NO KEY UPDATE;

-- name: PutStep :exec
-- A step keeps the place it was first reported at.
INSERT INTO bot_chat_steps (turn_id, step_id, parent_id, state, started_at, ended_at,
    key_version, words, output, output_size, output_at, cut_at, cut_bytes, withheld, exit_code)
VALUES (@turn_id, @step_id, sqlc.narg('parent_id'), @state, @started_at, sqlc.narg('ended_at'),
    sqlc.narg('key_version'), sqlc.narg('words'), sqlc.narg('output'), @output_size, sqlc.narg('output_at'),
    sqlc.narg('cut_at'), sqlc.narg('cut_bytes'), @withheld, sqlc.narg('exit_code'))
ON CONFLICT (turn_id, step_id) DO UPDATE SET
    parent_id = EXCLUDED.parent_id, state = EXCLUDED.state, started_at = EXCLUDED.started_at,
    ended_at = EXCLUDED.ended_at, key_version = EXCLUDED.key_version, words = EXCLUDED.words,
    output = EXCLUDED.output, output_size = EXCLUDED.output_size, output_at = EXCLUDED.output_at,
    cut_at = EXCLUDED.cut_at, cut_bytes = EXCLUDED.cut_bytes, withheld = EXCLUDED.withheld,
    exit_code = EXCLUDED.exit_code;

-- name: DropStepsPast :exec
-- Keeps the work's steps to their number, the oldest ended going first.
UPDATE bot_chat_steps s SET
    dropped = true, parent_id = NULL, key_version = NULL, words = NULL,
    output = NULL, output_size = 0, output_at = NULL, cut_at = NULL, cut_bytes = NULL
WHERE s.turn_id = @turn_id AND s.step_id IN (
    SELECT o.step_id FROM bot_chat_steps o WHERE o.turn_id = @turn_id AND NOT o.dropped
    ORDER BY o.state = 'running', o.seq
    LIMIT greatest((SELECT count(*) FROM bot_chat_steps n WHERE n.turn_id = @turn_id AND NOT n.dropped) - @keep::bigint, 0)
);

-- name: ForgetDroppedPast :exec
-- Keeps the rows of the work's dropped steps to their number, the oldest
-- going first. A step whose row went is counted again if reported again.
DELETE FROM bot_chat_steps s
WHERE s.turn_id = @turn_id AND s.step_id IN (
    SELECT o.step_id FROM bot_chat_steps o WHERE o.turn_id = @turn_id AND o.dropped
    ORDER BY o.seq DESC OFFSET @keep::bigint
);

-- name: DropOutputPast :exec
-- Keeps the work's output to its bytes: the running steps' and then the
-- newest ended keep theirs, and those past the bound lose it. The size
-- the output had stays, which tells it from a step that had none.
UPDATE bot_chat_steps s SET
    output = NULL, output_size = 0, output_at = NULL,
    cut_at = NULL, cut_bytes = coalesce(s.cut_bytes, s.output_size),
    key_version = CASE WHEN s.words IS NULL THEN NULL ELSE s.key_version END
FROM (
    SELECT o.step_id, sum(o.output_size) OVER (ORDER BY o.state = 'running' DESC, o.seq DESC) AS upto
    FROM bot_chat_steps o WHERE o.turn_id = @turn_id AND o.output IS NOT NULL
) kept
WHERE s.turn_id = @turn_id AND s.step_id = kept.step_id AND kept.upto > @keep::bigint;

-- name: ForgetStepOutputs :execrows
-- Removes at most batch of the outputs garam took longer ago than they
-- are kept, leaving the size each had.
UPDATE bot_chat_steps s SET
    output = NULL, output_size = 0, output_at = NULL,
    cut_at = NULL, cut_bytes = coalesce(s.cut_bytes, s.output_size),
    key_version = CASE WHEN s.words IS NULL THEN NULL ELSE s.key_version END
WHERE (s.turn_id, s.step_id) IN (
    SELECT o.turn_id, o.step_id FROM bot_chat_steps o
    WHERE o.output IS NOT NULL AND o.output_at < now() - @kept::interval
    ORDER BY o.output_at
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
);

-- name: ReadWork :one
-- The work of a turn of the organization under its present hand-out.
SELECT w.key_version, w.name, w.started_at, c.completed_at, w.news_at, w.done, w.total, w.failed, w.step_count,
    x.id AS conversation
FROM bot_chat_works w
JOIN bot_chat_turns c ON c.id = w.turn_id AND c.claim_id = w.claim_id
JOIN org_messages m ON m.id = c.message_id
JOIN bot_chat_contexts x ON x.org_grn = c.org_grn AND x.bot_grn = c.bot_grn AND x.person_grn = m.sender_grn
WHERE c.id = @id AND c.org_grn = @org_grn AND m.sender_grn = @person_grn;

-- name: ReadSteps :many
SELECT step_id, parent_id, state, started_at, ended_at, key_version, words, output, cut_at, cut_bytes, withheld, exit_code
FROM bot_chat_steps WHERE turn_id = @turn_id AND NOT dropped ORDER BY seq;

-- name: ReadTurnState :one
-- What a held request is told of a turn the bot was handed, and for how
-- many microseconds more it stays watched with nothing written.
SELECT claim_id,
    COALESCE(watched_until > now(), false)::boolean AS watched,
    GREATEST(COALESCE(EXTRACT(EPOCH FROM watched_until - now()) * 1000000, 0), 0)::bigint AS watched_for,
    (stopped_at IS NOT NULL)::boolean AS stopped
FROM bot_chat_turns
WHERE id = @id AND bot_grn = @bot_grn AND attempts > 0;

-- name: GoneTurn :one
SELECT true FROM bot_chat_gone_turns WHERE turn_id = @turn_id AND bot_grn = @bot_grn;

-- name: ForgetGoneTurns :exec
DELETE FROM bot_chat_gone_turns WHERE gone_at < now() - @kept::interval;

-- name: ViewWorks :many
-- The works of the turns a person gave the bots, and of the automations of
-- theirs, the latest first, and of no wait, which their bot made: the
-- open ones, and of those that ended the ones a report or a stop left
-- something of. A work is that of the turn's present hand-out.
SELECT c.id AS turn_id, c.message_id, c.message_seq, c.bot_grn, m.sent_at,
    (CASE
        WHEN c.stopped_at IS NOT NULL THEN 'stopped'
        WHEN c.completed_at IS NULL AND c.claim_id IS NULL THEN 'waiting'
        WHEN c.completed_at IS NULL THEN 'running'
        WHEN w.failed OR c.reply_is_notice OR c.reply_id IS NULL THEN 'failed'
        ELSE 'done'
    END)::text AS state,
    (CASE WHEN c.reply_is_notice THEN NULL ELSE c.reply_id END)::uuid AS answer_id,
    (CASE WHEN c.stopped_at IS NOT NULL THEN c.stopped_at ELSE c.completed_at END)::timestamptz AS ended_at,
    w.key_version, w.name, w.started_at, w.news_at, w.done, w.total,
    COALESCE(w.failed, false)::boolean AS failed, COALESCE(w.step_count, 0)::integer AS step_count,
    x.id AS conversation,
    md5(concat_ws(' ', c.claim_id, c.stopped_at, c.completed_at, c.reply_id, w::text)) AS stamp
FROM bot_chat_turns c
JOIN org_messages m ON m.id = c.message_id
LEFT JOIN bot_chat_works w ON w.turn_id = c.id AND w.claim_id = c.claim_id
LEFT JOIN bot_chat_contexts x ON x.org_grn = c.org_grn AND x.bot_grn = c.bot_grn AND x.person_grn = m.sender_grn
WHERE c.kind <> 'wait' AND c.org_grn = @org_grn AND m.org_grn = c.org_grn AND m.sender_grn = @person_grn
  AND c.bot_grn = ANY(@bot_grns::text[])
  AND (c.completed_at IS NULL OR w.turn_id IS NOT NULL OR c.stopped_at IS NOT NULL)
  AND (NOT @recent::boolean OR c.completed_at IS NULL OR c.completed_at > now() - @recent_for::interval)
  AND c.message_seq < @before
  AND (sqlc.narg('message_id')::uuid IS NULL OR c.message_id = sqlc.narg('message_id')::uuid)
ORDER BY c.message_seq DESC
LIMIT @max;

-- name: ViewedTurn :one
-- The turn of a message the person wrote, with the bot that has it.
SELECT c.id, c.bot_grn FROM bot_chat_turns c
JOIN org_messages m ON m.id = c.message_id
WHERE c.kind <> 'wait' AND c.message_id = @message_id AND c.org_grn = @org_grn AND m.sender_grn = @person_grn;

-- name: StampSteps :many
-- The stamps of the steps of the turn's present hand-out.
SELECT s.step_id, md5(s::text) AS stamp FROM bot_chat_steps s
JOIN bot_chat_works w ON w.turn_id = s.turn_id
JOIN bot_chat_turns c ON c.id = w.turn_id AND c.claim_id = w.claim_id
WHERE s.turn_id = @turn_id AND NOT s.dropped ORDER BY s.seq;

-- name: WatchChatTurn :exec
UPDATE bot_chat_turns c SET watched_until = now() + @watched::interval
FROM org_messages m
WHERE c.kind <> 'wait' AND m.id = c.message_id AND c.message_id = @message_id AND c.org_grn = @org_grn AND m.sender_grn = @person_grn
  AND c.completed_at IS NULL AND c.stopped_at IS NULL;

-- name: LockStopTurn :one
SELECT c.id, (c.completed_at IS NOT NULL)::boolean AS completed, (c.claim_id IS NULL)::boolean AS waiting
FROM bot_chat_turns c
JOIN org_messages m ON m.id = c.message_id
WHERE c.kind <> 'wait' AND c.message_id = @message_id AND c.org_grn = @org_grn AND m.sender_grn = @person_grn
FOR NO KEY UPDATE OF c;

-- name: StopChatTurn :exec
-- Marks the turn stopped, and ends one that waits.
UPDATE bot_chat_turns SET
    stopped_at = coalesce(stopped_at, now()),
    completed_at = CASE WHEN @waiting::boolean THEN now() ELSE completed_at END
WHERE id = @id;

-- name: EndStoppedChatTurns :exec
-- Ends the stopped turns whose time for a last report is past, with no
-- notice: the work says they were stopped.
-- A row another transaction holds is left to the next pass: two passes,
-- or a pass and a deletion, lock no rows in opposite orders.
UPDATE bot_chat_turns SET completed_at = now() WHERE id IN (
    SELECT s.id FROM bot_chat_turns s
    WHERE s.completed_at IS NULL AND s.stopped_at <= now() - @grace::interval
    ORDER BY s.message_seq
    FOR UPDATE SKIP LOCKED
);

-- name: CardTurns :many
-- The chat turns the bot holds and has not answered: the ones a card may
-- be asked under, of which there is meant to be one. A turn is in hand
-- once handed out, past its lease too, as a report and a reply take it:
-- nothing renews the lease while the bot works. One that nobody typed
-- and no process began is in nobody's hands.
SELECT t.id, t.org_grn, t.message_id, m.sender_grn
FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.bot_grn = @bot_grn AND t.claim_id IS NOT NULL
  AND t.completed_at IS NULL AND t.reply_id IS NULL AND t.stopped_at IS NULL
  AND (t.kind = 'chat' OR t.begun_at IS NOT NULL)
LIMIT 2;

-- name: TurnAskers :many
-- Who wrote the chat turns the bot holds in the organization and has
-- not answered, two at most: the caller only asks whether it is one.
SELECT DISTINCT m.sender_grn
FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.bot_grn = @bot_grn AND t.org_grn = @org_grn AND t.claim_id IS NOT NULL
  AND t.completed_at IS NULL AND t.reply_id IS NULL AND t.stopped_at IS NULL
  AND (t.kind = 'chat' OR t.begun_at IS NOT NULL)
LIMIT 2;

-- name: LockCardTurn :one
-- The turn a card is being asked under, locked while it is still in
-- hand.
SELECT t.id FROM bot_chat_turns t
WHERE t.bot_grn = @bot_grn AND t.id = @id AND t.claim_id IS NOT NULL
  AND t.completed_at IS NULL AND t.reply_id IS NULL AND t.stopped_at IS NULL
  AND (t.kind = 'chat' OR t.begun_at IS NOT NULL)
FOR UPDATE OF t;

-- name: TurnHasCard :one
SELECT EXISTS (SELECT 1 FROM bot_chat_cards WHERE turn_id = @turn_id)::boolean AS asked;

-- name: CardsSince :one
SELECT count(*) FROM bot_chat_cards WHERE bot_grn = @bot_grn AND asked_at > now() - @span::interval;

-- name: WithdrawOpenCards :exec
UPDATE bot_chat_cards SET state = 'withdrawn'
WHERE org_grn = @org_grn AND bot_grn = @bot_grn AND person_grn = @person_grn AND state = 'open';

-- name: ConversationID :one
SELECT id FROM bot_chat_contexts
WHERE org_grn = @org_grn AND bot_grn = @bot_grn AND person_grn = @person_grn;

-- name: InsertCard :exec
INSERT INTO bot_chat_cards (id, org_grn, bot_grn, person_grn, turn_id, kind, revision, sealed, key_version, question_id, automation_id)
VALUES (@id, @org_grn, @bot_grn, @person_grn, @turn_id, @kind, @revision, @sealed, @key_version, sqlc.narg('question_id'),
    sqlc.narg('automation_id'));

-- name: ReadCard :one
SELECT k.id, k.org_grn, k.bot_grn, k.person_grn, k.kind, k.state, k.revision, k.sealed, k.key_version,
    k.asked_at, t.message_id AS turn_message_id, x.id AS conversation
FROM bot_chat_cards k
JOIN bot_chat_turns t ON t.id = k.turn_id
JOIN bot_chat_contexts x ON x.org_grn = k.org_grn AND x.bot_grn = k.bot_grn AND x.person_grn = k.person_grn
WHERE k.org_grn = @org_grn AND k.person_grn = @person_grn AND k.id = @id;

-- name: CardShows :one
-- The bot of a card, and the automation it shows, which never change.
SELECT bot_grn, automation_id FROM bot_chat_cards
WHERE org_grn = @org_grn AND person_grn = @person_grn AND id = @id;

-- name: LockCard :one
SELECT id FROM bot_chat_cards
WHERE org_grn = @org_grn AND person_grn = @person_grn AND id = @id
FOR UPDATE;

-- name: ListCards :many
-- A person's cards in an organization, the latest first: those of their
-- chat with one bot, or of all where bot_grn is empty.
SELECT k.id, k.org_grn, k.bot_grn, k.person_grn, k.kind, k.state, k.revision, k.sealed, k.key_version,
    k.asked_at, t.message_id AS turn_message_id, x.id AS conversation
FROM bot_chat_cards k
JOIN bot_chat_turns t ON t.id = k.turn_id
JOIN bot_chat_contexts x ON x.org_grn = k.org_grn AND x.bot_grn = k.bot_grn AND x.person_grn = k.person_grn
WHERE k.org_grn = @org_grn AND k.person_grn = @person_grn
  AND (@bot_grn::text = '' OR k.bot_grn = @bot_grn::text)
  AND (NOT @open_only::boolean OR k.state = 'open')
  AND (sqlc.narg('before_at')::timestamptz IS NULL
       OR (k.asked_at, k.id::text) < (sqlc.narg('before_at')::timestamptz, @before_id::text))
ORDER BY k.asked_at DESC, k.id DESC
LIMIT @max;

-- name: CardAnsweredBy :one
-- The card the message answers.
SELECT k.id, k.org_grn, k.bot_grn, k.person_grn, k.kind, k.state, k.revision, k.sealed, k.key_version,
    k.asked_at, t.message_id AS turn_message_id, x.id AS conversation
FROM bot_chat_cards k
JOIN bot_chat_turns t ON t.id = k.turn_id
JOIN bot_chat_contexts x ON x.org_grn = k.org_grn AND x.bot_grn = k.bot_grn AND x.person_grn = k.person_grn
WHERE k.org_grn = @org_grn AND k.answer_message_id = @message_id;

-- name: CardWaitsBeside :one
-- Whether a card of the conversation the message was written in is still
-- open, and was asked before it.
SELECT EXISTS (
    SELECT 1 FROM org_messages m
    JOIN bot_chat_cards k ON k.org_grn = m.org_grn AND k.bot_grn = m.recipient_grn AND k.person_grn = m.sender_grn
    WHERE m.org_grn = @org_grn AND m.id = @message_id AND k.state = 'open' AND k.asked_at < m.sent_at
)::boolean AS waits;

-- name: SaveCard :exec
UPDATE bot_chat_cards SET sealed = @sealed, key_version = @key_version, revision = @revision
WHERE id = @id;

-- name: SetCardAnswered :exec
UPDATE bot_chat_cards SET state = 'answered', answered_at = now(), answer_message_id = sqlc.narg('answer_message_id')
WHERE id = @id;

-- name: OpenCardOfQuestion :one
-- The open card that draws the question, asked of person, locked.
SELECT k.id, k.bot_grn FROM bot_chat_cards k
WHERE k.org_grn = @org_grn AND k.question_id = @question_id AND k.person_grn = @person_grn AND k.state = 'open'
FOR UPDATE;

-- The cards asked of a person who is erased go with their chats' turns;
-- this takes what no turn of theirs holds.
-- name: DeleteCardsOf :exec
DELETE FROM bot_chat_cards WHERE person_grn = @person_grn;

-- name: TurnInHand :one
-- A turn the bot was handed and has not completed, of a kind whose
-- conversation it reads back.
SELECT t.org_grn, t.claim_id, t.message_seq, m.sender_grn
FROM bot_chat_turns t JOIN org_messages m ON m.id = t.message_id
WHERE t.id = @id AND t.bot_grn = @bot_grn AND t.kind IN ('chat', 'automation')
  AND t.attempts > 0 AND t.completed_at IS NULL;

-- name: EarlierMessages :many
-- What the person and the bot wrote to each other before the turn at
-- message_seq, the newest first: the messages before it, and the answers
-- to those, which may have come after it. garam's notices are neither's
-- words. A message bears the mark of outside words where it began, or
-- answers, a turn whose run had them, and where no run of such a turn is
-- known: the run was removed, the message of the turn was deleted or it
-- had none, and what is not known is read as outside. No more is read
-- than budget bytes of bodies and the message that passes it.
SELECT e.id, e.sender_grn, e.recipient_grn, e.body, e.body_sealed, e.key_version, e.sent_at, e.outside
FROM (
SELECT m.id, m.sender_grn, m.recipient_grn, m.body, m.body_sealed, m.key_version, m.sent_at, m.seq,
    COALESCE(SUM(octet_length(m.body) + COALESCE(octet_length(m.body_sealed), 0))
        OVER (ORDER BY m.seq DESC ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS newer_bytes,
    COALESCE((
        SELECT bool_or(r.outside) FROM bot_chat_turns t JOIN bot_runs r ON r.turn_id = t.id
        WHERE t.message_id = m.id OR t.reply_id = m.id
    ), true)::boolean AS outside
FROM org_messages m
WHERE m.org_grn = @org_grn AND NOT m.to_group
  AND ((m.sender_grn = @person_grn AND m.recipient_grn = @bot_grn)
    OR (m.sender_grn = @bot_grn AND m.recipient_grn = @person_grn))
  AND (m.seq < @message_seq::bigint OR m.id IN (
      SELECT t.reply_id FROM bot_chat_turns t JOIN org_messages a ON a.id = t.message_id
      WHERE a.org_grn = @org_grn AND a.sender_grn = @person_grn AND a.recipient_grn = @bot_grn
        AND a.seq < @message_seq::bigint AND t.reply_id IS NOT NULL
  ))
  AND NOT EXISTS (SELECT 1 FROM bot_chat_turns n WHERE n.reply_id = m.id AND n.reply_is_notice)
ORDER BY m.seq DESC
LIMIT @max
) e
WHERE e.newer_bytes <= @budget::bigint
ORDER BY e.seq DESC;
