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
SELECT a.id, a.kind, a.name_sealed, a.key_version, d.state AS domain_state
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
