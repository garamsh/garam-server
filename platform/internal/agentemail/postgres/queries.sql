-- HoldConnecting has connectings run one after the other, so that no
-- two pass a limit at once.
-- name: HoldConnecting :exec
SELECT pg_advisory_xact_lock(hashtextextended('email domains', 0));

-- HoldName has what changes who has a name run one after the other.
-- name: HoldName :exec
SELECT pg_advisory_xact_lock(hashtextextended('email domain ' || @name::text, 0));

-- name: CountLive :one
SELECT count(*) FILTER (WHERE state <> 'ended') AS live,
    count(*) FILTER (WHERE state = 'pending') AS pending
FROM email_domains WHERE org_grn = $1;

-- name: CountAllPending :one
SELECT count(*) FROM email_domains WHERE state = 'pending';

-- name: InsertDomain :exec
INSERT INTO email_domains (id, org_grn, name, proof, receives, records, state, changes,
    created_at, next_look_at, made_at_service, connected_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- MadeByGaram answers whether garam put the name at the service for a
-- row that has not been released.
-- name: MadeByGaram :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE name = $1 AND made_at_service);

-- name: GetDomain :one
SELECT * FROM email_domains WHERE id = $1 AND org_grn = $2 AND NOT org_gone;

-- ShareDomain is GetDomain that holds the row, so that the domain does
-- not end before an address on it is written.
-- name: ShareDomain :one
SELECT * FROM email_domains WHERE id = $1 AND org_grn = $2 AND NOT org_gone FOR SHARE;

-- name: LiveName :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE org_grn = $1 AND name = $2 AND state <> 'ended');

-- name: DomainName :one
SELECT name FROM email_domains WHERE id = $1;

-- name: LockDomain :one
SELECT * FROM email_domains WHERE id = $1 FOR UPDATE;

-- name: ListDomains :many
SELECT * FROM email_domains WHERE org_grn = @org_grn AND NOT org_gone
    AND (sqlc.narg(after_at)::timestamptz IS NULL OR created_at < sqlc.narg(after_at)
        OR (created_at = sqlc.narg(after_at) AND id > sqlc.narg(after_id)::uuid))
ORDER BY created_at DESC, id LIMIT @most::integer;

-- name: LiveDomains :many
SELECT * FROM email_domains WHERE org_grn = $1 AND NOT org_gone AND state <> 'ended' ORDER BY created_at DESC, id;

-- HoldBriefly has a lock that is not had soon refuse rather than keep
-- a database connection waiting.
-- name: HoldBriefly :exec
SELECT set_config('lock_timeout', '2s', true);

-- name: PruneConnects :exec
DELETE FROM email_connects WHERE at <= @since AND NOT unsettled;

-- name: CountConnects :one
SELECT count(*) FILTER (WHERE org_grn = @org_grn) AS of_org,
    count(*) FILTER (WHERE by_grn = @by_grn) AS of_person,
    count(*) AS of_all
FROM email_connects WHERE counted AND at > @since;

-- CountAsking counts the connectings that are being asked about now.
-- name: CountAsking :one
SELECT count(*) FILTER (WHERE org_grn = @org_grn) AS of_org,
    count(*) FILTER (WHERE by_grn = @by_grn) AS of_person,
    count(*) AS of_all
FROM email_connects WHERE org_grn <> '' AND asking_until > @now;

-- name: CountPendingBy :one
SELECT count(*) FROM email_domains WHERE connected_by = $1 AND state = 'pending';

-- Asking counts who is asking of one name now.
-- name: Asking :one
SELECT count(*) FILTER (WHERE org_grn = @org_grn) AS of_org,
    count(*) FILTER (WHERE org_grn = '') AS of_garam,
    count(*) AS of_all
FROM email_connects WHERE name = @name AND asking_until > @now;

-- name: InsertConnect :exec
INSERT INTO email_connects (id, org_grn, by_grn, name, at, asking_until, counted)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ConnectStands :one
SELECT EXISTS (SELECT 1 FROM email_connects WHERE id = $1 AND unsettled);

-- name: SettleConnect :exec
UPDATE email_connects SET asking_until = NULL, unsettled = false WHERE id = $1;

-- name: AbandonConnect :exec
UPDATE email_connects SET asking_until = NULL, counted = $2 WHERE id = $1;

-- name: SettleName :exec
UPDATE email_connects SET asking_until = NULL, unsettled = false
WHERE name = @name AND (asking_until IS NULL OR asking_until <= @now);

-- name: DeleteConnect :exec
DELETE FROM email_connects WHERE id = $1;

-- LeftNames are those a request was asking of and did not settle.
-- name: LeftNames :many
SELECT DISTINCT name FROM email_connects
WHERE unsettled AND (asking_until IS NULL OR asking_until <= @now);

-- name: RenewedSince :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE name = @name AND renewed_at > @since);

-- name: OweRenewal :exec
UPDATE email_domains SET renewed_at = @now, renewal_owed = true
WHERE name = @name AND state <> 'ended';

-- name: Renew :exec
UPDATE email_domains
SET records = jsonb_set(records, '{signing}', @signing::jsonb),
    renewal_owed = false, made_at_service = true
WHERE name = @name AND state <> 'ended';

-- name: ForgoRenewal :exec
UPDATE email_domains SET renewal_owed = false WHERE name = $1;

-- name: DueDomains :many
SELECT * FROM email_domains WHERE state <> 'ended' AND next_look_at <= $1
ORDER BY state = 'pending', next_look_at, id LIMIT $2;

-- name: PendingDomains :many
SELECT * FROM email_domains WHERE name = $1 AND state = 'pending' ORDER BY created_at, id;

-- name: HeldByOther :one
SELECT EXISTS (SELECT 1 FROM email_domains
    WHERE name = $1 AND id <> $2 AND state IN ('connected', 'doubted', 'stopped'));

-- name: UpdateDomain :exec
UPDATE email_domains SET state = $2, changes = $3, found = $4, next_look_at = $5, looked_at = $6,
    lost_since = $7, gone_since = $8, unanswered_since = $9, rival_id = $10, rival_since = $11
WHERE id = $1;

-- name: PressDomain :execrows
UPDATE email_domains SET pressed_at = @now
WHERE id = @id AND (pressed_at IS NULL OR pressed_at <= @since);

-- name: UnusedNames :many
SELECT name FROM email_domains GROUP BY name
HAVING bool_or(made_at_service) AND bool_and(state = 'ended');

-- name: NameUnused :one
SELECT coalesce(bool_or(made_at_service) AND bool_and(state = 'ended'), false)::boolean
FROM email_domains WHERE name = $1;

-- name: NameLive :one
SELECT EXISTS (SELECT 1 FROM email_domains WHERE name = $1 AND state <> 'ended');

-- name: ForgetMade :exec
UPDATE email_domains SET made_at_service = false WHERE name = $1;

-- HoldMailboxes has what changes an organization's addresses and settings
-- run one after the other.
-- name: HoldMailboxes :exec
SELECT pg_advisory_xact_lock(hashtextextended('email mailboxes ' || @org_grn::text, 0));

-- name: RegistrationOf :one
SELECT owner_grn, state FROM registered_bots WHERE grn = @bot_grn AND org_grn = @org_grn FOR SHARE;

-- ClusterBot answers whether the identifier is an organization's bot that
-- no member registered.
-- name: ClusterBot :one
SELECT EXISTS (SELECT 1 FROM bot_identifiers
    WHERE grn = @bot_grn::text AND kind <> 'registered' AND 'grn:root/iam/org/' || grn_org(grn) = @org_grn::text);

-- LiveBot answers whether an organization's bot that no member registered
-- is there now.
-- name: LiveBot :one
SELECT (EXISTS (SELECT 1 FROM placed_bots p WHERE p.grn = @bot_grn::text AND p.org_grn = @org_grn::text)
    OR EXISTS (SELECT 1 FROM bots b WHERE b.grn = @bot_grn::text AND b.org_grn = @org_grn::text))::boolean;

-- PolicyKnows answers whether the policy service is told of the bot: by
-- the rows a bot is told of from, an ended registration among them. It
-- does not call policy_entity_state, which reads a service's tables.
-- name: PolicyKnows :one
SELECT (EXISTS (SELECT 1 FROM bots b WHERE b.grn = @bot_grn::text AND bot_is(b.grn, 'recorded'))
    OR EXISTS (SELECT 1 FROM placed_bots p WHERE p.grn = @bot_grn::text)
    OR EXISTS (SELECT 1 FROM registered_bots r WHERE r.grn = @bot_grn::text))::boolean;

-- name: GetSettings :one
SELECT * FROM email_settings WHERE org_grn = $1 AND bot_grn = $2;

-- name: SetSettings :exec
INSERT INTO email_settings (org_grn, bot_grn, enabled, value, version)
VALUES (@org_grn, @bot_grn, @enabled, @value, 1)
ON CONFLICT (org_grn, bot_grn) DO UPDATE
SET enabled = excluded.enabled, value = excluded.value, version = email_settings.version + 1;

-- name: BumpSettings :exec
UPDATE email_settings SET version = version + 1 WHERE org_grn = $1 AND bot_grn = $2;

-- RecordEmailChange is the access log's line of a change of a bot's
-- email, in the change's transaction. Who made it is the connection's
-- garam.change.
-- name: RecordEmailChange :exec
INSERT INTO org_changes (org_grn, kind, item, before, after)
VALUES (@org_grn::text, 'organization', @bot_grn::text, @before::jsonb, @after::jsonb);

-- name: MoveAddress :exec
UPDATE email_addresses SET domain_id = $2 WHERE id = $1 AND org_grn = $3;

-- name: GetDigestKey :one
SELECT digest_key_sealed, key_version FROM email_org_states WHERE org_grn = $1;

-- name: InsertDigestKey :exec
INSERT INTO email_org_states (org_grn, digest_key_sealed, key_version) VALUES ($1, $2, $3);

-- HeldAddresses are those the bot holds, with what became of each one's
-- domain.
-- name: HeldAddresses :many
SELECT a.id, a.kind, a.name_sealed, a.key_version, d.state AS domain_state, d.looked_at
FROM email_address_holders h
JOIN email_addresses a ON a.id = h.address_id
JOIN email_domains d ON d.id = a.domain_id
WHERE h.org_grn = $1 AND h.bot_grn = $2 AND h.held_until IS NULL
ORDER BY h.held_from, a.id;

-- name: AddressByDigest :one
SELECT id FROM email_addresses WHERE org_grn = $1 AND name_digest = $2;

-- name: HadByAnother :one
SELECT EXISTS (SELECT 1 FROM email_address_holders WHERE address_id = $1 AND bot_grn <> $2);

-- name: InsertAddress :exec
INSERT INTO email_addresses (id, org_grn, domain_id, kind, name_sealed, name_digest, key_version, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: HoldAddress :exec
INSERT INTO email_address_holders (address_id, org_grn, bot_grn, held_from) VALUES ($1, $2, $3, $4)
ON CONFLICT (address_id) WHERE held_until IS NULL DO NOTHING;

-- ActiveMember answers the person where they are an active member, and
-- holds the row, so that they cannot leave before what names them is
-- written.
-- name: ActiveMember :one
SELECT user_grn FROM org_members
WHERE org_grn = $1 AND user_grn = $2 AND suspended_at IS NULL FOR SHARE;

-- name: Team :one
SELECT grn FROM groups WHERE org_grn = $1 AND grn = $2 FOR SHARE;

-- name: ListReaders :many
SELECT reader_grn FROM email_readers WHERE org_grn = $1 AND bot_grn = $2 ORDER BY reader_grn;

-- name: ClearReaders :exec
DELETE FROM email_readers WHERE org_grn = $1 AND bot_grn = $2;

-- name: AddReader :exec
INSERT INTO email_readers (org_grn, bot_grn, reader_grn) VALUES ($1, $2, $3);

-- MayRead is by rows alone: who answers for the bot, the owner of an
-- active registration standing for it with no row, and its readers, each
-- while an active member.
-- name: MayRead :one
SELECT EXISTS (
    SELECT 1 FROM org_members m
    WHERE m.org_grn = @org_grn AND m.user_grn = @person_grn::text AND m.suspended_at IS NULL AND (
        EXISTS (SELECT 1 FROM bot_answerers a
            WHERE a.org_grn = m.org_grn AND a.bot_grn = @bot_grn::text AND a.person_grn = m.user_grn)
        OR EXISTS (SELECT 1 FROM registered_bots r
            WHERE r.grn = @bot_grn::text AND r.org_grn = m.org_grn AND r.state = 'active' AND r.owner_grn = m.user_grn)
        OR EXISTS (SELECT 1 FROM email_readers e
            WHERE e.org_grn = m.org_grn AND e.bot_grn = @bot_grn::text AND (e.reader_grn = m.user_grn
                OR e.reader_grn IN (SELECT g.group_grn FROM group_members g WHERE g.member_grn = m.user_grn)))));

-- name: BotsOnDomain :many
SELECT DISTINCT h.bot_grn FROM email_address_holders h
JOIN email_addresses a ON a.id = h.address_id
WHERE h.org_grn = $1 AND a.domain_id = $2 AND h.held_until IS NULL
ORDER BY h.bot_grn;

-- UnownedBots are those that hold an address and have nobody who answers:
-- no name in bot_answerers and no active registration whose owner is
-- not suspended.
-- name: UnownedBots :many
SELECT DISTINCT h.bot_grn FROM email_address_holders h
WHERE h.org_grn = @org_grn AND h.held_until IS NULL AND h.bot_grn > @after::text
    AND NOT EXISTS (SELECT 1 FROM bot_answerers a WHERE a.org_grn = h.org_grn AND a.bot_grn = h.bot_grn)
    AND NOT EXISTS (SELECT 1 FROM registered_bots r
        JOIN org_members m ON m.org_grn = r.org_grn AND m.user_grn = r.owner_grn AND m.suspended_at IS NULL
        WHERE r.org_grn = h.org_grn AND r.grn = h.bot_grn AND r.state = 'active')
ORDER BY h.bot_grn LIMIT @most::int;

-- PartyNames are what people, teams and registered bots of an
-- organization are called.
-- name: PartyNames :many
SELECT u.grn, u.nickname AS name FROM users u
JOIN org_members m ON m.user_grn = u.grn AND m.org_grn = @org_grn
WHERE u.grn = ANY(@grns::text[])
UNION ALL
SELECT g.grn, g.name FROM groups g WHERE g.org_grn = @org_grn AND g.grn = ANY(@grns::text[])
UNION ALL
SELECT r.grn, r.name FROM registered_bots r WHERE r.org_grn = @org_grn AND r.grn = ANY(@grns::text[]);

-- The email that comes.

-- NameRows are the rows that had a domain name to receive, of any
-- organization that is still there.
-- name: NameRows :many
SELECT org_grn, changes FROM email_domains WHERE name = @name AND receives AND NOT org_gone;

-- name: DigestKeyOf :one
SELECT digest_key_sealed, key_version FROM email_org_states WHERE org_grn = $1;

-- name: HolderAt :one
SELECT a.id AS address_id, h.bot_grn
FROM email_addresses a
JOIN email_address_holders h ON h.address_id = a.id
JOIN email_settings s ON s.org_grn = h.org_grn AND s.bot_grn = h.bot_grn AND s.enabled
WHERE a.org_grn = @org_grn AND a.name_digest = @name_digest
  AND h.held_from <= @received AND (h.held_until IS NULL OR h.held_until > @received);

-- name: EmailKept :one
SELECT EXISTS (SELECT 1 FROM emails WHERE source_id = $1 AND address_id = $2);

-- name: EmailSetAside :one
SELECT EXISTS (SELECT 1 FROM email_take_failures WHERE source_id = $1 AND address_id = $2 AND set_aside_at IS NOT NULL);

-- What is counted by an hour's bounds: what was kept, and what was worked
-- on and is not, but the email asked about.
-- name: ReceivedSince :one
SELECT
    ((SELECT count(*) FROM emails e WHERE e.org_grn = @org_grn AND e.address_id = @address_id AND e.kept_at >= @since)
    + (SELECT count(*) FROM email_take_failures f WHERE f.org_grn = @org_grn AND f.address_id = @address_id
        AND f.tried_at >= @since AND f.source_id <> @source_id))::integer AS of_address,
    ((SELECT count(*) FROM emails k WHERE k.org_grn = @org_grn AND k.kept_at >= @since)
    + (SELECT count(*) FROM email_take_failures t WHERE t.org_grn = @org_grn AND t.tried_at >= @since
        AND NOT (t.source_id = @source_id AND t.address_id = @address_id)))::integer AS of_org;

-- name: NoteTried :exec
INSERT INTO email_take_failures (source_id, address_id, org_grn, bot_grn, attempts, tried_at)
VALUES (@source_id, @address_id, @org_grn, @bot_grn, 0, @tried_at)
ON CONFLICT (source_id, address_id) DO UPDATE SET tried_at = excluded.tried_at;

-- name: CountFailure :one
INSERT INTO email_take_failures (source_id, address_id, org_grn, bot_grn, attempts, tried_at, set_aside_at)
VALUES (@source_id, @address_id, @org_grn, @bot_grn, 1, now(), CASE WHEN @bound::integer <= 1 THEN now() END)
ON CONFLICT (source_id, address_id) DO UPDATE SET attempts = email_take_failures.attempts + 1,
    set_aside_at = CASE WHEN email_take_failures.attempts + 1 >= @bound THEN now() END
RETURNING (set_aside_at IS NOT NULL)::boolean AS set_aside;

-- name: ForgetFailures :exec
DELETE FROM email_take_failures WHERE source_id = $1 AND address_id = $2;

-- name: RetrySetAside :many
DELETE FROM email_take_failures WHERE set_aside_at IS NOT NULL RETURNING source_id, address_id, org_grn;

-- A source keeps an email 14 days at the most, so an older count is of
-- one that is gone.
-- name: ForgetOldFailures :exec
DELETE FROM email_take_failures WHERE tried_at < @before;

-- What an organization's email takes of its storage: its attachments and
-- its sealed text.
-- name: EmailBytes :one
SELECT ((SELECT coalesce(sum(size), 0) FROM email_attachments a WHERE a.org_grn = @org_grn)
    + (SELECT coalesce(sum(size), 0) FROM (
        SELECT DISTINCT copy, number, size FROM email_send_attachments c WHERE c.org_grn = @org_grn) copies)
    + (SELECT coalesce(sum(octet_length(content_sealed)), 0) FROM emails e WHERE e.org_grn = @org_grn)
    + (SELECT coalesce(sum(octet_length(content_sealed)), 0) FROM email_sends s WHERE s.org_grn = @org_grn))::bigint;

-- name: KeepThreadID :exec
INSERT INTO email_thread_ids (org_grn, bot_grn, id_digest, thread_id) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING;

-- ThreadOfID is the thread of an ID garam kept for the bot, of which
-- the address wrote or was sent an email.
-- name: ThreadOfID :one
SELECT i.thread_id FROM email_thread_ids i
JOIN email_thread_parties p ON p.thread_id = i.thread_id AND p.address_digest = @address_digest
WHERE i.org_grn = @org_grn AND i.bot_grn = @bot_grn AND i.id_digest = @id_digest;

-- name: InsertThread :exec
INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at) VALUES ($1, $2, $3, $4, $4);

-- name: TouchThread :exec
UPDATE email_threads SET last_at = greatest(last_at, @at) WHERE id = @id;

-- name: AddParty :exec
INSERT INTO email_thread_parties (org_grn, thread_id, address_digest) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: MessageSeen :one
SELECT EXISTS (SELECT 1 FROM emails WHERE org_grn = $1 AND bot_grn = $2 AND message_digest = $3 AND sender_known);

-- name: InsertEmail :exec
INSERT INTO emails (id, org_grn, bot_grn, thread_id, address_id, source_id, received_at, size, attachments,
    spam, virus, sender_known, automatic, cut, attachments_dropped, repeated, held, message_digest,
    content_sealed, key_version, kept_at, virus_checked, subject_signed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23);

-- name: InsertAttachment :exec
INSERT INTO email_attachments (email_id, number, org_grn, size, file_key_sealed, key_version)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertEmailRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, thread_id, of_type, of_id)
VALUES (@owner_grn, @org_grn::text, 'mail', @link, @thread_id, 'email', @of_id) ON CONFLICT DO NOTHING;

-- An owner has at most @most rows of email that could not be read.
-- name: InsertUnreadRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
SELECT @owner_grn, @org_grn::text, 'mail', @link, 'unread', @of_id
WHERE (SELECT count(*) FROM inbox_rows r
       WHERE r.owner_grn = @owner_grn AND r.org_grn = @org_grn::text AND r.of_type = 'unread') < @most::integer
ON CONFLICT DO NOTHING;

-- name: DeleteUnreadRows :exec
DELETE FROM inbox_rows WHERE org_grn = @org_grn::text AND of_type = 'unread' AND of_id = @of_id::uuid;

-- ListForDeletion names objects to delete from a time on.
-- name: ListForDeletion :exec
INSERT INTO email_object_deletions (object, org_grn, due_from)
SELECT unnest(@objects::text[]), @org_grn, @due_from
ON CONFLICT (object) DO UPDATE SET due_from = excluded.due_from;

-- name: UnlistDeletions :exec
DELETE FROM email_object_deletions WHERE object = ANY(@objects::text[]);

-- name: DueDeletions :many
SELECT object, due_from FROM email_object_deletions
WHERE due_from <= now() AND (due_from, object) > (@after_due::timestamptz, @after_object::text)
ORDER BY due_from, object LIMIT @most;

-- One send at a time counts what the deployment has sent.
-- name: HoldSending :exec
SELECT pg_advisory_xact_lock(hashtextextended('email sends', 0));

-- name: SendByID :one
SELECT * FROM email_sends WHERE org_grn = $1 AND bot_grn = $2 AND id = $3;

-- name: SendingStopped :one
SELECT EXISTS (SELECT 1 FROM email_sending_states WHERE org_grn = $1 AND stopped_at IS NOT NULL);

-- EmailToAnswer is one a list or a thread has, which a held one is not.
-- name: EmailToAnswer :one
SELECT thread_id, sender_known, content_sealed, key_version FROM emails
WHERE org_grn = $1 AND bot_grn = $2 AND id = $3 AND NOT held;

-- name: SenderNames :one
SELECT o.name AS org_name, coalesce(r.name, '')::text AS bot_name
FROM orgs o
LEFT JOIN registered_bots r ON r.org_grn = o.grn AND r.grn = @bot_grn
WHERE o.grn = @org_grn;

-- name: ReturnsOf :many
SELECT kind FROM email_returns WHERE org_grn = @org_grn AND address_digest = ANY(@digests::bytea[]);

-- name: CountSentTo :one
SELECT
    (SELECT count(*) FROM email_send_addresses b WHERE b.org_grn = @org_grn AND b.bot_grn = @bot_grn
        AND b.counted_at > @since)::integer AS bot,
    (SELECT count(*) FROM email_send_addresses o WHERE o.org_grn = @org_grn AND o.counted_at > @since)::integer AS org,
    (SELECT count(*) FROM email_send_addresses d WHERE d.counted_at > @since)::integer AS deployment;

-- The three below answer when the nth oldest that counts was counted,
-- by which a limit has room again.
-- name: NthOfBot :one
SELECT counted_at FROM email_send_addresses
WHERE org_grn = @org_grn AND bot_grn = @bot_grn AND counted_at > @since
ORDER BY counted_at OFFSET @skip::integer LIMIT 1;

-- name: NthOfOrg :one
SELECT counted_at FROM email_send_addresses
WHERE org_grn = @org_grn AND counted_at > @since
ORDER BY counted_at OFFSET @skip::integer LIMIT 1;

-- name: NthOfDeployment :one
SELECT counted_at FROM email_send_addresses
WHERE counted_at > @since
ORDER BY counted_at OFFSET @skip::integer LIMIT 1;

-- name: InsertSend :exec
INSERT INTO email_sends (key, id, org_grn, bot_grn, thread_id, address_id, state, revision, why, automatic,
    answers_email, request_digest, size, attachments, created_at, state_at, content_sealed, key_version,
    asked_by, was_delayed)
VALUES ($1, $2, $3, $4, $5, $6, $7, 1, $8, $9, $10, $11, $12, $13, $14, $14, $15, $16, $17, $18);

-- name: InsertSendAddress :exec
INSERT INTO email_send_addresses (send_key, number, org_grn, bot_grn, address_digest, counted_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: InsertSendRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, thread_id, of_type, of_id)
VALUES (@owner_grn, @org_grn::text, @kind::text, @link, @thread_id, 'email_send', @of_id::uuid) ON CONFLICT DO NOTHING;

-- name: SettleSend :one
UPDATE email_sends SET state = @state, state_at = now(), service_id = sqlc.narg('service_id')
WHERE org_grn = @org_grn AND key = @key AND state = 'sending'
RETURNING bot_grn, thread_id, why, was_delayed;

-- The sends that are not at their end, by the index of them: the ended
-- ones grow without bound.
-- name: CountSendsByState :many
SELECT state, count(*) AS sends FROM email_sends
WHERE state IN ('waiting', 'delayed', 'sending', 'unclear') GROUP BY state;

-- CountWaiting is what waits of a bot and of its organization, and since
-- when the oldest of each.
-- name: CountWaiting :one
SELECT count(*) FILTER (WHERE bot_grn = @bot_grn) AS bot,
    count(*) AS org,
    coalesce(min(created_at) FILTER (WHERE bot_grn = @bot_grn), now())::timestamptz AS bot_since,
    coalesce(min(created_at), now())::timestamptz AS org_since
FROM email_sends WHERE org_grn = @org_grn AND state = 'waiting';

-- DueSends are those time or their domain has something to do to. Each
-- organization's first comes before any's second, so that what fails of
-- one keeps no other waiting.
-- name: DueSends :many
SELECT org_grn, bot_grn, id, (state = 'delayed')::boolean AS delayed FROM (
    SELECT s.org_grn, s.bot_grn, s.id, s.state, s.state_at, s.key,
        row_number() OVER (PARTITION BY s.org_grn ORDER BY s.state_at, s.key) AS turn
    FROM email_sends s
    LEFT JOIN (
        SELECT h.org_grn, h.bot_grn, h.address_id, d.state, d.looked_at FROM email_address_holders h
        JOIN email_addresses a ON a.id = h.address_id
        JOIN email_domains d ON d.id = a.domain_id
        WHERE h.held_until IS NULL
    ) f ON f.org_grn = s.org_grn AND f.bot_grn = s.bot_grn AND f.address_id = s.address_id
    WHERE s.state IN ('waiting', 'delayed', 'sending') AND (
        (s.state = 'waiting' AND s.created_at <= @lapsed_before)
        OR (s.state = 'sending' AND s.state_at <= @lost_before)
        OR (s.state <> 'sending' AND coalesce(f.state, 'ended') NOT IN ('connected', 'doubted'))
        OR (s.state = 'delayed' AND f.state = 'connected' AND f.looked_at > @looked_after::timestamptz))
) due
ORDER BY turn, state_at, key
LIMIT @most::integer;

-- name: SendsOfBot :many
SELECT * FROM email_sends
WHERE org_grn = @org_grn AND bot_grn = @bot_grn
    AND (@state::text = '' OR state = @state)
    AND (sqlc.narg(thread_id)::uuid IS NULL OR thread_id = sqlc.narg(thread_id))
    AND (sqlc.narg(after_at)::timestamptz IS NULL
        OR (created_at, key) < (sqlc.narg(after_at), sqlc.narg(after_key)::uuid))
ORDER BY created_at DESC, key DESC
LIMIT @most::integer;

-- name: PressSend :exec
UPDATE email_sends SET state = @state, state_at = @state_at, automatic = @automatic, again = sqlc.narg(again),
    was_delayed = was_delayed OR @state::text = 'delayed'
WHERE org_grn = @org_grn AND key = @key;

-- UncountSendAddresses takes a send out of the limits until it is pressed.
-- name: UncountSendAddresses :exec
UPDATE email_send_addresses SET counted_at = NULL WHERE org_grn = @org_grn AND send_key = @send_key;

-- name: RewriteSend :exec
UPDATE email_sends SET content_sealed = @content_sealed, key_version = @key_version, size = @size
WHERE org_grn = @org_grn AND key = @key;

-- name: DeleteSendAddresses :exec
DELETE FROM email_send_addresses WHERE org_grn = @org_grn AND send_key = @send_key;

-- name: DeleteSendRows :exec
DELETE FROM inbox_rows WHERE org_grn = @org_grn::text AND of_type = 'email_send' AND of_id = @of_id::uuid AND kind = 'request';

-- A return names its send by a tag or by the service's ID.
-- name: SendOfReturn :one
SELECT org_grn, bot_grn, key FROM email_sends
WHERE key = ANY(@keys::uuid[]) OR (@service_id::text <> '' AND service_id = @service_id)
LIMIT 1;

-- name: SendByKey :one
SELECT * FROM email_sends WHERE org_grn = $1 AND key = $2;

-- name: MarkReturned :execrows
UPDATE email_send_addresses SET returned = @kind::text, report = sqlc.narg(report)
WHERE org_grn = @org_grn AND send_key = @send_key AND address_digest = @address_digest
    AND returned IS DISTINCT FROM 'complaint'
    AND NOT (returned IS NOT DISTINCT FROM 'bounce' AND @kind::text = 'suppressed');

-- A report is never made less of by a bounce that follows it, and one
-- that is certain takes the place of an estimated one.
-- name: KeepReturn :exec
INSERT INTO email_returns (org_grn, address_digest, kind, at, estimated)
VALUES (@org_grn, @address_digest, @kind, @at, @estimated)
ON CONFLICT (org_grn, address_digest) DO UPDATE SET kind = excluded.kind, at = excluded.at, estimated = excluded.estimated
WHERE email_returns.kind <> 'complaint'
    OR (email_returns.estimated AND excluded.kind = 'complaint' AND NOT excluded.estimated);

-- name: ReturnSend :exec
UPDATE email_sends SET state = 'returned', state_at = @state_at
WHERE org_grn = @org_grn AND key = @key AND state IN ('sent', 'unclear');

-- What came back counts towards a stop from when sending was last
-- resumed. A report of several addresses is one. Only the latest rows
-- the counts are over are read.
-- name: CountReturned :one
SELECT count(*) FILTER (WHERE returned IN ('bounce', 'complaint') AND n <= @returns_over::integer) AS returns,
    count(DISTINCT coalesce(report, send_key::text))
        FILTER (WHERE returned = 'complaint' AND n <= @reports_over::integer) AS reports
FROM (
    SELECT latest.returned, latest.report, latest.send_key,
        row_number() OVER (ORDER BY latest.counted_at DESC, latest.send_key, latest.number) AS n
    FROM (
        SELECT a.returned, a.report, a.send_key, a.number, a.counted_at
        FROM email_send_addresses a
        WHERE a.org_grn = @org_grn AND a.counted_at IS NOT NULL
            AND a.counted_at > coalesce((SELECT s.resumed_at FROM email_sending_states s WHERE s.org_grn = @org_grn),
                '-infinity'::timestamptz)
        ORDER BY a.counted_at DESC, a.send_key, a.number
        LIMIT greatest(@returns_over::integer, @reports_over::integer)
    ) latest
) last;

-- name: StopSending :execrows
INSERT INTO email_sending_states (org_grn, stopped_at) VALUES (@org_grn, @at)
ON CONFLICT (org_grn) DO UPDATE SET stopped_at = excluded.stopped_at
WHERE email_sending_states.stopped_at IS NULL;

-- name: ResumeSending :execrows
UPDATE email_sending_states SET stopped_at = NULL, resumed_at = @at
WHERE org_grn = @org_grn AND stopped_at IS NOT NULL;

-- name: SendingState :one
SELECT stopped_at, resumed_at FROM email_sending_states WHERE org_grn = $1;

-- name: RecordSendingChange :exec
INSERT INTO org_changes (org_grn, event, kind, actor_kind)
VALUES (@org_grn::text, @event::text, 'organization', 'garam');

-- name: Administrators :many
SELECT user_grn FROM org_members
WHERE org_grn = $1 AND role IN ('owner', 'admin') AND suspended_at IS NULL
ORDER BY user_grn;

-- name: ReturnKindOf :one
SELECT kind, estimated FROM email_returns WHERE org_grn = $1 AND address_digest = $2;

-- name: DeleteBounce :exec
DELETE FROM email_returns WHERE org_grn = $1 AND address_digest = $2 AND (kind = 'bounce' OR estimated);

-- name: OrgExists :one
SELECT EXISTS (SELECT 1 FROM orgs WHERE grn = $1);

-- name: InsertSendAttachment :exec
INSERT INTO email_send_attachments (send_key, number, org_grn, size, copy, what_sealed, file_key_sealed, key_version)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SendAttachments :many
SELECT * FROM email_send_attachments WHERE org_grn = $1 AND send_key = $2 ORDER BY number;

-- name: ExportDomains :many
SELECT d.id::text AS key, json_strip_nulls(json_build_object('id', d.id, 'organization', d.org_grn, 'name', d.name,
    'state', d.state, 'receives', d.receives, 'records', d.records, 'changes', d.changes, 'connectedAt', d.created_at, 'connectedBy', nullif(d.connected_by, ''))) AS value
FROM email_domains d
WHERE d.org_grn = @org_grn AND NOT d.org_gone AND d.id::text > @after::text
ORDER BY d.id::text LIMIT @most;

-- name: ExportAddresses :many
SELECT a.id, d.name AS domain, a.domain_id, a.kind, a.name_sealed, a.key_version, a.created_at
FROM email_addresses a JOIN email_domains d ON d.id = a.domain_id
WHERE a.org_grn = @org_grn AND a.id::text > @after::text
ORDER BY a.id::text LIMIT @most;

-- name: ExportHolders :many
SELECT (h.address_id::text || ' ' || extract(epoch from h.held_from))::text AS key,
    json_strip_nulls(json_build_object('addressId', h.address_id, 'bot', h.bot_grn, 'from', h.held_from, 'until', h.held_until)) AS value
FROM email_address_holders h
WHERE h.org_grn = @org_grn AND (h.address_id::text || ' ' || extract(epoch from h.held_from)) > @after::text
ORDER BY (h.address_id::text || ' ' || extract(epoch from h.held_from)) LIMIT @most;

-- name: ExportSettings :many
SELECT s.bot_grn AS key, json_build_object('bot', s.bot_grn, 'enabled', s.enabled, 'value', s.value, 'version', s.version) AS value
FROM email_settings s
WHERE s.org_grn = @org_grn AND s.bot_grn > @after::text
ORDER BY s.bot_grn LIMIT @most;

-- name: ExportReaders :many
SELECT (r.bot_grn || ' ' || r.reader_grn)::text AS key, json_build_object('bot', r.bot_grn, 'reader', r.reader_grn) AS value
FROM email_readers r
WHERE r.org_grn = @org_grn AND (r.bot_grn || ' ' || r.reader_grn) > @after::text
ORDER BY (r.bot_grn || ' ' || r.reader_grn) LIMIT @most;

-- name: ExportSendingState :many
SELECT e.org_grn AS key, json_strip_nulls(json_build_object('stoppedAt', e.stopped_at, 'resumedAt', e.resumed_at)) AS value
FROM email_sending_states e
WHERE e.org_grn = @org_grn AND e.org_grn > @after::text
ORDER BY e.org_grn LIMIT @most;

-- name: ExportThreads :many
SELECT t.id::text AS key, json_build_object('id', t.id, 'bot', t.bot_grn, 'createdAt', t.created_at, 'lastAt', t.last_at) AS value
FROM email_threads t
WHERE t.org_grn = @org_grn AND t.id::text > @after::text
ORDER BY t.id::text LIMIT @most;

-- name: ExportEmails :many
SELECT id, org_grn, bot_grn, thread_id, address_id, received_at, spam, virus, sender_known, automatic, cut,
    attachments_dropped, repeated, content_sealed, key_version
FROM emails
WHERE org_grn = @org_grn AND NOT spam AND NOT held AND id::text > @after::text
    AND (received_at, id) >= (@since_at::timestamptz, @since_id::uuid)
ORDER BY id::text LIMIT @most;

-- name: ExportEmailAttachments :many
SELECT number, size, file_key_sealed, key_version FROM email_attachments
WHERE org_grn = @org_grn AND email_id = @email_id
ORDER BY number;

-- name: ExportSends :many
SELECT * FROM email_sends
WHERE org_grn = @org_grn AND cleared_at IS NULL AND key::text > @after::text
    AND (created_at, key) >= (@since_at::timestamptz, @since_id::uuid)
ORDER BY key::text LIMIT @most;

-- name: ExportEmailRecords :many
SELECT id::text AS key, json_build_object('id', id, 'organization', org_grn, 'bot', bot_grn, 'thread', thread_id,
    'addressId', address_id, 'receivedAt', received_at, 'virus', virus, 'senderKnown', sender_known,
    'automatic', automatic, 'cut', cut, 'attachmentsDropped', attachments_dropped, 'repeated', repeated) AS value
FROM emails
WHERE org_grn = @org_grn AND NOT spam AND NOT held AND id::text > @after::text
ORDER BY id::text LIMIT @most;

-- name: ExportSendRecords :many
SELECT key::text AS key, json_strip_nulls(json_build_object('messageId', key, 'id', id, 'organization', org_grn,
    'bot', bot_grn, 'thread', thread_id, 'addressId', address_id, 'state', state, 'why', why, 'automatic', automatic,
    'answersEmail', answers_email, 'createdAt', created_at, 'stateAt', state_at, 'again', again, 'contentDeletedAt', cleared_at)) AS value
FROM email_sends
WHERE org_grn = @org_grn AND key::text > @after::text
ORDER BY key::text LIMIT @most;

-- The times the lists of a file write are in UTC, whatever zone the
-- server keeps.
-- name: SayUTC :exec
SET LOCAL TIME ZONE 'UTC';

-- ExportOldestKept answers the oldest email of the newest @skip + 1, which
-- is where a file that holds no more begins.
-- name: ExportOldestKept :one
SELECT at::timestamptz AS at, id::uuid AS id FROM (
    SELECT e.received_at AS at, e.id FROM emails e WHERE e.org_grn = @org_grn AND NOT e.spam AND NOT e.held
    UNION ALL
    SELECT s.created_at AS at, s.key AS id FROM email_sends s WHERE s.org_grn = @org_grn AND s.cleared_at IS NULL
) m
ORDER BY at DESC, id DESC OFFSET @skip LIMIT 1;

-- name: ExportEmailCount :one
SELECT ((SELECT count(*) FROM emails e WHERE e.org_grn = @org_grn AND NOT e.spam AND NOT e.held)
    + (SELECT count(*) FROM email_sends s WHERE s.org_grn = @org_grn AND s.cleared_at IS NULL))::bigint AS emails;

-- name: ExportAddress :one
SELECT a.id, d.name AS domain, a.name_sealed, a.key_version
FROM email_addresses a JOIN email_domains d ON d.id = a.domain_id
WHERE a.org_grn = @org_grn AND a.id = @id;

-- name: CompanysDomain :one
SELECT EXISTS (SELECT 1 FROM email_domains
WHERE name = @name AND NOT org_gone AND state IN ('connected', 'doubted', 'stopped'));

-- A stop has a row of its own, which names the organization.
-- name: InsertStopRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
VALUES (@owner_grn, @org_grn::text, 'event', @link, 'email_stop', @of_id::uuid);

-- CloseSendsOfDomain refuses what has not gone from the addresses of a
-- domain that ends.
-- name: CloseSendsOfDomain :many
UPDATE email_sends s SET state = 'refused', state_at = @state_at
FROM email_addresses a
WHERE a.id = s.address_id AND a.domain_id = @domain_id AND s.state IN ('waiting', 'delayed')
RETURNING s.org_grn, s.bot_grn, s.key, s.thread_id, s.why, s.was_delayed;

-- ExpiredEmail is what is due to be deleted for its age: spam by when it
-- came, and a send that reached nobody by when it ended. Spam that a
-- send not yet settled answers stays, as a press may read it. Each
-- organization's first comes before any's second. What this pass could
-- not delete is left out.
-- name: ExpiredEmail :many
SELECT org_grn, of, spam FROM (
    SELECT org_grn, of, spam, at, row_number() OVER (PARTITION BY org_grn ORDER BY at, of) AS turn
    FROM (
        SELECT e.org_grn, e.id AS of, true AS spam, e.received_at AS at
        FROM emails e WHERE e.spam AND e.received_at <= @spam_before
            AND NOT EXISTS (SELECT 1 FROM email_sends a WHERE a.org_grn = e.org_grn AND a.answers_email = e.id
                AND a.state IN ('waiting', 'delayed', 'sending', 'unclear'))
        UNION ALL
        SELECT s.org_grn, s.key AS of, false AS spam, s.state_at AS at
        FROM email_sends s
        WHERE s.state IN ('refused', 'lapsed', 'failed') AND s.cleared_at IS NULL
            AND s.state_at <= @unsent_before
    ) due
    WHERE org_grn <> ALL(@skip_orgs::text[]) AND of <> ALL(@skip::uuid[])
) turns
ORDER BY turn, at, of LIMIT @most;

-- HoldThreadOfEmail locks the thread before what is in it is deleted, in
-- the order that deleting an organization takes them.
-- name: HoldThreadOfEmail :exec
SELECT t.id FROM email_threads t JOIN emails e ON e.org_grn = t.org_grn AND e.thread_id = t.id
WHERE e.org_grn = @org_grn AND e.id = @id FOR UPDATE OF t;

-- name: HoldThreadOfSend :exec
SELECT t.id FROM email_threads t JOIN email_sends s ON s.org_grn = t.org_grn AND s.thread_id = t.id
WHERE s.org_grn = @org_grn AND s.key = @key FOR UPDATE OF t;

-- name: DeleteSpam :many
DELETE FROM emails e WHERE e.org_grn = @org_grn AND e.id = @id AND e.spam AND e.received_at <= @before
    AND NOT EXISTS (SELECT 1 FROM email_sends a WHERE a.org_grn = e.org_grn AND a.answers_email = e.id
        AND a.state IN ('waiting', 'delayed', 'sending', 'unclear'))
RETURNING e.thread_id;
-- DeleteEmptyThread deletes a thread with neither an email nor a send, and
-- so takes no send with it.
-- name: DeleteEmptyThread :exec
DELETE FROM email_threads t WHERE t.org_grn = @org_grn AND t.id = @id
    AND NOT EXISTS (SELECT 1 FROM emails e WHERE e.org_grn = t.org_grn AND e.thread_id = t.id)
    AND NOT EXISTS (SELECT 1 FROM email_sends s WHERE s.org_grn = t.org_grn AND s.thread_id = t.id);

-- name: ClearSend :execrows
UPDATE email_sends SET content_sealed = NULL, key_version = NULL, cleared_at = now()
WHERE org_grn = @org_grn AND key = @key AND cleared_at IS NULL
    AND state IN ('refused', 'lapsed', 'failed') AND state_at <= @before;

-- name: DeleteClearedCopies :exec
DELETE FROM email_send_attachments WHERE org_grn = @org_grn AND send_key = @send_key;

-- An address that was counted stays, as a keyed digest: the limits and
-- the counts towards a stop read it.
-- name: DeleteUncountedAddresses :exec
DELETE FROM email_send_addresses WHERE org_grn = @org_grn AND send_key = @send_key AND counted_at IS NULL;

-- ReadThreads lists a bot's threads, the newest first: in the spam
-- folder those with spam in them, and else those with an email that is
-- no spam or a send that went or is on its way. A send that a person
-- ended may have gone, and is shown as one that did.
-- name: ReadThreads :many
SELECT t.id, t.last_at,
    ((SELECT count(*) FROM emails e WHERE e.org_grn = t.org_grn AND e.thread_id = t.id
            AND NOT e.held AND e.spam = @spam::boolean)
        + (SELECT count(*) FROM email_sends s WHERE s.org_grn = t.org_grn AND s.thread_id = t.id
            AND NOT @spam::boolean AND s.state IN ('sent', 'returned', 'unclear', 'ended')))::integer AS count,
    EXISTS (SELECT 1 FROM email_sends s WHERE s.org_grn = t.org_grn AND s.thread_id = t.id
        AND s.state = 'waiting') AS waiting
FROM email_threads t
WHERE t.org_grn = @org_grn AND t.bot_grn = @bot_grn
    AND (sqlc.narg(thread)::uuid IS NULL OR t.id = sqlc.narg(thread)::uuid)
    AND (sqlc.narg(after_at)::timestamptz IS NULL OR t.last_at < sqlc.narg(after_at)
        OR (t.last_at = sqlc.narg(after_at) AND t.id > sqlc.narg(after_id)::uuid))
    AND (EXISTS (SELECT 1 FROM emails e WHERE e.org_grn = t.org_grn AND e.thread_id = t.id
            AND NOT e.held AND e.spam = @spam::boolean)
        OR (NOT @spam::boolean AND EXISTS (SELECT 1 FROM email_sends s
            WHERE s.org_grn = t.org_grn AND s.thread_id = t.id
                AND s.state IN ('sent', 'returned', 'unclear', 'ended', 'waiting', 'delayed', 'sending'))))
ORDER BY t.last_at DESC, t.id LIMIT @most::integer;

-- ThreadEnds is the oldest and the newest of each thread in one folder,
-- by which a thread is listed: of what came and went, and only where
-- there is none of that, of what is still to go.
-- name: ThreadEnds :many
SELECT thread_id, of, sent, content_sealed, key_version FROM (
    SELECT went.*,
        row_number() OVER (PARTITION BY went.thread_id ORDER BY went.pending, went.at, went.of) AS oldest,
        row_number() OVER (PARTITION BY went.thread_id ORDER BY went.pending, went.at DESC, went.of DESC) AS newest
    FROM (
        SELECT e.thread_id, e.id AS of, false AS sent, false AS pending, e.received_at AS at,
            e.content_sealed, e.key_version
        FROM emails e
        WHERE e.org_grn = @org_grn AND e.thread_id = ANY(@threads::uuid[]) AND NOT e.held
            AND e.spam = @spam::boolean
        UNION ALL
        SELECT s.thread_id, s.key AS of, true AS sent, s.state IN ('waiting', 'delayed', 'sending') AS pending,
            coalesce((SELECT min(a.counted_at) FROM email_send_addresses a WHERE a.send_key = s.key),
                s.created_at) AS at,
            s.content_sealed, s.key_version
        FROM email_sends s
        WHERE s.org_grn = @org_grn AND s.thread_id = ANY(@threads::uuid[]) AND NOT @spam::boolean
            AND s.state IN ('sent', 'returned', 'unclear', 'ended', 'waiting', 'delayed', 'sending')
    ) went
) ends
WHERE oldest = 1 OR newest = 1
ORDER BY thread_id, oldest;

-- ThreadEmails is what came and went in a thread, the oldest first, each
-- with the size of what is sealed of it. A send's time is when it was
-- first counted as handed over, not when it was asked.
-- name: ThreadEmails :many
SELECT of, sent, at, size FROM (
    SELECT e.id AS of, false AS sent, e.received_at AS at, octet_length(e.content_sealed)::bigint AS size
    FROM emails e
    WHERE e.org_grn = @org_grn AND e.thread_id = @thread AND NOT e.held
    UNION ALL
    SELECT s.key AS of, true AS sent,
        coalesce((SELECT min(a.counted_at) FROM email_send_addresses a WHERE a.send_key = s.key),
            s.created_at) AS at,
        coalesce(octet_length(s.content_sealed), 0)::bigint AS size
    FROM email_sends s
    WHERE s.org_grn = @org_grn AND s.thread_id = @thread
        AND s.state IN ('sent', 'returned', 'unclear', 'ended')
) went
WHERE sqlc.narg(after_at)::timestamptz IS NULL OR at > sqlc.narg(after_at)
    OR (at = sqlc.narg(after_at) AND of > sqlc.narg(after_id)::uuid)
ORDER BY at, of LIMIT @most::integer;

-- name: ThreadEmail :one
SELECT * FROM emails WHERE org_grn = @org_grn AND id = @id;

-- name: ThreadSend :one
SELECT * FROM email_sends WHERE org_grn = @org_grn AND key = @key;

-- name: ThreadAttachments :many
SELECT number, size FROM email_attachments
WHERE org_grn = @org_grn AND email_id = @email_id ORDER BY number;
-- DropHeld deletes the held email whose connection ended: its domain's
-- row is ended, or the address is now on a connecting made after the
-- email came.
-- name: DropHeld :exec
DELETE FROM emails e USING email_addresses a, email_domains d
WHERE e.held AND a.org_grn = e.org_grn AND a.id = e.address_id AND d.id = a.domain_id
    AND (d.state = 'ended' OR e.received_at < d.created_at);

-- HeldDue is the held email whose domain has gone on, the first received
-- first, each organization's first before any's second.
-- name: HeldDue :many
SELECT id, org_grn, bot_grn FROM (
    SELECT e.id, e.org_grn, e.bot_grn, e.received_at,
        row_number() OVER (PARTITION BY e.org_grn ORDER BY e.received_at, e.id) AS turn
    FROM emails e
    JOIN email_addresses a ON a.org_grn = e.org_grn AND a.id = e.address_id
    JOIN email_domains d ON d.id = a.domain_id
    WHERE e.held AND d.state IN ('connected', 'doubted') AND e.received_at >= d.created_at
        AND e.id <> ALL(@skip::uuid[]) AND e.org_grn <> ALL(@skip_orgs::text[])
) due
ORDER BY turn, received_at, id LIMIT @most;

-- HoldOrgOfEmail keeps the organization from being deleted until the
-- transaction ends, and answers none where it went.
-- name: HoldOrgOfEmail :execrows
SELECT 1 FROM orgs WHERE grn = @org_grn::text FOR KEY SHARE;

-- name: HoldOrgOfDomain :exec
SELECT 1 FROM orgs o JOIN email_domains d ON d.org_grn = o.grn
WHERE d.id = @id FOR KEY SHARE OF o;

-- name: LockHeld :one
SELECT e.received_at, e.sender_known, e.spam, e.content_sealed, e.key_version
FROM emails e
JOIN email_addresses a ON a.org_grn = e.org_grn AND a.id = e.address_id
JOIN email_domains d ON d.id = a.domain_id
WHERE e.org_grn = @org_grn AND e.id = @id AND e.held
    AND d.state IN ('connected', 'doubted') AND e.received_at >= d.created_at
FOR UPDATE OF e;

-- name: ReleaseEmail :exec
UPDATE emails SET held = false, thread_id = @thread_id WHERE org_grn = @org_grn AND id = @id;

-- RecordDomainChange is the access log's line of a domain garam stopped
-- or ended, in the change's transaction.
-- name: RecordDomainChange :exec
INSERT INTO org_changes (org_grn, event, kind, item, actor_kind)
VALUES (@org_grn::text, @event::text, 'organization', @name::text, 'garam');

-- name: InsertDomainRow :exec
INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, notice)
VALUES (@owner_grn, @org_grn::text, 'event', @link, 'email_domain', @of_id::uuid, @notice::text);
