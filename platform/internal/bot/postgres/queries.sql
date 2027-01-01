-- A declaration write and a bot token's holds the instance's row
-- first, as internal/app's credential writes do, so a record's
-- positions are drawn and committed in one order and no tombstone lands
-- while a bot's token is written. It answers the database's time.
-- name: HoldInstance :one
SELECT now()::timestamptz AS decided_at FROM instances WHERE grn = $1 FOR NO KEY UPDATE;

-- name: LockOrgPages :exec
-- LockPages in internal/org, for a write of all the instances of the
-- organization. It is taken before their rows.
SELECT pg_advisory_xact_lock(hashtextextended(@org_grn::text, 0));

-- name: HoldOrgInstances :many
-- HoldInstance for every instance of the organization, in one order.
SELECT grn, now()::timestamptz AS decided_at FROM instances
WHERE org_grn = @org_grn::text ORDER BY grn FOR NO KEY UPDATE;

-- name: InstanceExists :one
SELECT grn FROM instances WHERE grn = $1;

-- Declarations (ADR-0187). Every write runs inside HoldInstance.

-- name: GetDeclarationForWrite :one
SELECT * FROM bot_declarations WHERE id = $1 FOR UPDATE;

-- An identifier is reserved the first time it is placed, and never
-- released: none answers a row where the identifier was taken before.
-- name: ReserveDeclarationID :execrows
INSERT INTO bot_declaration_ids (id) VALUES ($1) ON CONFLICT (id) DO NOTHING;

-- name: AdvanceDeclarationHead :one
INSERT INTO bot_declaration_heads (instance_grn, head) VALUES ($1, 1)
ON CONFLICT (instance_grn) DO UPDATE SET head = bot_declaration_heads.head + 1
RETURNING head;

-- name: WriteDeclaration :one
INSERT INTO bot_declarations (id, instance_grn, generation, kind, namespace, name,
                                  object, object_sealed, key_version, last_seq, tombstoned, created_at, updated_at, traceparent)
VALUES (sqlc.arg('id'), sqlc.arg('instance_grn'), sqlc.arg('generation'), sqlc.arg('kind'),
        sqlc.arg('namespace'), sqlc.arg('name'), sqlc.narg('object'), sqlc.narg('object_sealed'), sqlc.arg('key_version'), sqlc.arg('last_seq'),
        sqlc.arg('tombstoned'), sqlc.arg('written_at'), sqlc.arg('written_at'), sqlc.narg('traceparent'))
ON CONFLICT (id) DO UPDATE
SET generation = EXCLUDED.generation, kind = EXCLUDED.kind, namespace = EXCLUDED.namespace,
    name = EXCLUDED.name, object = EXCLUDED.object, object_sealed = EXCLUDED.object_sealed, key_version = EXCLUDED.key_version, last_seq = EXCLUDED.last_seq,
    tombstoned = EXCLUDED.tombstoned, updated_at = EXCLUDED.updated_at,
    traceparent = EXCLUDED.traceparent
RETURNING *;

-- The object as the column keeps it, which its sealed value holds and a
-- connector is handed.
-- name: NormalObject :one
SELECT (sqlc.arg('object')::jsonb)::text AS object;

-- name: ListPlacesRunning :many
SELECT i.grn, i.name,
       count(*) FILTER (WHERE d.kind = 'Bot')::int AS bots,
       bool_or(NOT d.tombstoned)::boolean AS declared,
       (c.last_contact_at + make_interval(secs =>
            COALESCE((r.report -> 'connector' ->> 'contactInterval')::float8, @interval_seconds::float8) + @grace_seconds::float8) >= now()
        AND r.report -> 'connector' ->> 'mode' IS DISTINCT FROM 'reportOnly'
        AND NOT bool_or(d.tombstoned AND d.updated_at < now() - make_interval(secs => @slow_seconds::float8)))::boolean AS reachable
FROM instances i
JOIN instance_contacts c ON c.instance_grn = i.grn
JOIN running_declarations d ON d.instance_grn = i.grn
LEFT JOIN bot_reports r ON r.instance_grn = i.grn
WHERE i.org_grn = @org_grn::text
GROUP BY i.grn, i.name, c.last_contact_at, r.instance_grn
ORDER BY i.name, i.grn;

-- name: ListLiveDeclarationIDs :many
SELECT id FROM bot_declarations WHERE instance_grn = $1 AND NOT tombstoned ORDER BY last_seq;

-- name: AppendDeclarationChange :exec
INSERT INTO bot_declaration_changes (instance_grn, seq, op, declaration_id, generation, object, object_sealed, key_version, written_at, traceparent)
VALUES (sqlc.arg('instance_grn'), sqlc.arg('seq'), sqlc.arg('op'), sqlc.arg('declaration_id'),
        sqlc.arg('generation'), sqlc.narg('object'), sqlc.narg('object_sealed'), sqlc.arg('key_version'), sqlc.arg('written_at'), sqlc.narg('traceparent'));

-- The changes past retention go, and the record's purged position
-- moves to the last of them (DECL-6). A record's positions are written
-- in time order, so what goes is a prefix of its log.
-- name: PurgeDeclarationChanges :exec
WITH purged AS (
    DELETE FROM bot_declaration_changes c
    WHERE c.instance_grn = sqlc.arg('instance_grn') AND c.written_at < sqlc.arg('before')
    RETURNING c.seq
)
UPDATE bot_declaration_heads h
SET purged_through = GREATEST(h.purged_through, (SELECT max(p.seq) FROM purged p))
WHERE h.instance_grn = sqlc.arg('instance_grn') AND EXISTS (SELECT 1 FROM purged);

-- name: NotifyDeclarations :exec
SELECT pg_notify('garam_bot_declarations', sqlc.arg('instance_grn')::text);

-- A record that wrote nothing stands at position 0, purged through -1.
-- name: GetDeclarationPosition :one
SELECT COALESCE(h.head, 0)::bigint AS head, COALESCE(h.purged_through, -1)::bigint AS purged_through
FROM instances c LEFT JOIN bot_declaration_heads h ON h.instance_grn = c.grn
WHERE c.grn = $1;

-- What a person named the record and its organization (DECL-20).
-- name: GetDeclarationPlace :one
SELECT left(o.name, 256)::text AS organization, left(i.name, 256)::text AS cluster,
       o.bot_internet, o.bot_hosts
FROM instances i JOIN orgs o ON o.grn = i.org_grn
WHERE i.grn = $1;

-- name: GetLiveDeclaration :one
SELECT * FROM bot_declarations WHERE instance_grn = $1 AND id = $2 AND NOT tombstoned;

-- name: ListLiveDeclarations :many
SELECT * FROM bot_declarations WHERE instance_grn = $1 AND NOT tombstoned ORDER BY last_seq;

-- name: ListLiveDeclarationsAfter :many
SELECT * FROM bot_declarations
WHERE instance_grn = sqlc.arg('instance_grn') AND NOT tombstoned AND last_seq > sqlc.arg('after')
ORDER BY last_seq LIMIT sqlc.arg('max_rows');

-- name: ListDeclarationChangesAfter :many
SELECT * FROM bot_declaration_changes
WHERE instance_grn = sqlc.arg('instance_grn') AND seq > sqlc.arg('after')
ORDER BY seq LIMIT sqlc.arg('max_rows');

-- Whether a change after seq says what the declaration is by then.
-- name: DeclarationChangesLater :one
SELECT EXISTS (SELECT 1 FROM bot_declaration_changes
    WHERE instance_grn = @instance_grn AND declaration_id = @declaration_id AND seq > @seq)::boolean AS later;

-- Reports (ADR-0188).

-- The identifiers of ids a declaration of the record holds, live or
-- tombstoned (REP-8).
-- name: ListPlacedDeclarationIDs :many
SELECT id FROM bot_declarations
WHERE instance_grn = sqlc.arg('instance_grn') AND id = ANY(sqlc.arg('ids')::text[]);

-- The report accepted last is the one kept, whatever its observedAt
-- (REP-5): a connector sends an unchanged observation again, and each
-- arrival renews received_at.
-- name: KeepReport :exec
INSERT INTO bot_reports (instance_grn, observed_at, received_at, report)
VALUES (sqlc.arg('instance_grn'), sqlc.arg('observed_at'), now(), sqlc.arg('report'))
ON CONFLICT (instance_grn) DO UPDATE
SET observed_at = EXCLUDED.observed_at, received_at = EXCLUDED.received_at, report = EXCLUDED.report;

-- name: GetReport :one
SELECT c.grn, r.report
FROM instances c
LEFT JOIN bot_reports r ON r.instance_grn = c.grn
WHERE c.grn = $1;

-- Whether the record's kept report shows a cluster-owned object under
-- kind, namespace and name (gbo ADR 0089 decision 4).
-- name: ReportHolds :one
SELECT EXISTS (
    SELECT 1 FROM bot_reports
    WHERE instance_grn = sqlc.arg('instance_grn') AND report -> 'objects' @> jsonb_build_array(jsonb_build_object(
        'owner', 'cluster', 'kind', sqlc.arg('kind')::text,
        'namespace', sqlc.arg('namespace')::text, 'name', sqlc.arg('name')::text))
) AS held;

-- Bot tokens (ADR-0189).

-- The declared bot placed on the record; none answers zero rows. It
-- takes no lock of its own: RecordBotToken runs inside HoldInstance,
-- the record row's FOR NO KEY UPDATE that every declaration write also
-- takes, so no tombstone lands before the token is written.
-- name: PlacingDeclarationExists :one
SELECT id FROM placed_bots
WHERE id = sqlc.arg('id') AND instance_grn = sqlc.arg('instance_grn');

-- name: SweepBotTokens :exec
DELETE FROM bot_tokens WHERE instance_grn = $1 AND expires_at <= now();

-- The token goes in under the key the actor's token was exchanged
-- under, read again here, so a key revoked since the actor resolved
-- writes nothing and answers zero rows.
-- name: InsertBotToken :one
INSERT INTO bot_tokens (token_hash, instance_grn, key_id, declaration_id, scope, jkt, issued_at, expires_at)
SELECT sqlc.arg('token_hash'), t.instance_grn, t.key_id, sqlc.arg('declaration_id'), sqlc.arg('scope'),
       sqlc.arg('jkt'), now(), now() + sqlc.arg('ttl')::interval
FROM instance_tokens t
JOIN instance_keys k ON k.id = t.key_id
WHERE t.token_hash = sqlc.arg('actor_hash') AND t.instance_grn = sqlc.arg('instance_grn')
  AND t.expires_at > now()
  AND k.revoked_at IS NULL AND (k.retires_at IS NULL OR k.retires_at > now())
RETURNING expires_at;

-- A token is live while it has not expired and the connector key it
-- was minted under is neither revoked nor past its rollover, which no
-- delete covers, and while its bot is placed on the record.
-- name: ResolveBotToken :one
SELECT b.instance_grn, b.declaration_id, b.jkt, b.expires_at FROM bot_tokens b
JOIN instance_keys k ON k.id = b.key_id
JOIN placed_bots p ON p.id = b.declaration_id AND p.instance_grn = b.instance_grn
WHERE b.token_hash = $1 AND b.expires_at > now()
  AND k.revoked_at IS NULL AND (k.retires_at IS NULL OR k.retires_at > now());

-- name: DeleteDeclarationBotTokens :exec
DELETE FROM bot_tokens WHERE declaration_id = $1;

-- name: DeleteInstallationBotTokens :exec
DELETE FROM bot_tokens t USING instances i
WHERE t.instance_grn = i.grn AND i.installation_grn = $1;

-- What kind of bot has the identifier (migration 000190); none answers
-- zero rows.
-- name: GetBotIdentifierKind :one
SELECT kind FROM bot_identifiers WHERE grn = $1;

-- Availability (ADR-0197). Every write runs inside HoldInstance.

-- name: ListLiveBotIDs :many
SELECT id FROM placed_bots WHERE instance_grn = $1 ORDER BY id;

-- name: ListInstancesWithBots :many
SELECT DISTINCT instance_grn FROM placed_bots ORDER BY instance_grn;

-- name: GetBotPlace :one
SELECT instance_grn FROM placed_bots WHERE id = grn_id(sqlc.arg('bot_grn')) AND grn = sqlc.arg('bot_grn');

-- Where each of the named bots is placed, at the database's time.
-- name: ListBotPlaces :many
SELECT grn, instance_grn, now()::timestamptz AS judged_at FROM placed_bots
WHERE id = ANY (ARRAY(SELECT grn_id(g) FROM unnest(sqlc.arg('bot_grns')::text[]) AS g))
  AND grn = ANY (sqlc.arg('bot_grns')::text[]);

-- name: ListReportArrivals :many
SELECT instance_grn, report, received_at FROM bot_reports
WHERE instance_grn = ANY (sqlc.arg('instance_grns')::text[]);

-- The kept report with the time it arrived by the database's clock.
-- name: GetReportArrival :one
SELECT report, received_at FROM bot_reports WHERE instance_grn = $1;

-- name: GetAvailabilityKept :one
SELECT status, reason FROM bot_availability WHERE bot_id = $1;

-- A judgement that differs in status or reason is a new version, held
-- since now.
-- name: WriteAvailability :exec
INSERT INTO bot_availability (bot_id, status, reason, observed_generation, since, reported)
VALUES (sqlc.arg('bot_id'), sqlc.arg('status'), sqlc.arg('reason'), sqlc.narg('observed_generation'),
        sqlc.arg('since'), sqlc.narg('reported'))
ON CONFLICT (bot_id) DO UPDATE
SET status = EXCLUDED.status, reason = EXCLUDED.reason, observed_generation = EXCLUDED.observed_generation,
    since = EXCLUDED.since, reported = EXCLUDED.reported,
    version = nextval('bot_availability_version_seq');

-- What the place reported moves without a new version while status and
-- reason stand.
-- name: RefreshAvailability :exec
UPDATE bot_availability SET observed_generation = sqlc.narg('observed_generation'), reported = sqlc.narg('reported')
WHERE bot_id = sqlc.arg('bot_id');

-- name: NotifyAvailability :exec
SELECT pg_notify('garam_bot_availability', sqlc.arg('bot_grn')::text);

-- name: GetAvailability :one
SELECT d.instance_grn, a.status, a.reason, a.observed_generation, a.since, a.version, a.reported,
       r.observed_at AS report_observed_at
FROM placed_bots d
JOIN bot_availability a ON a.bot_id = d.id
LEFT JOIN bot_reports r ON r.instance_grn = d.instance_grn
WHERE d.id = grn_id(sqlc.arg('bot_grn')) AND d.grn = sqlc.arg('bot_grn');

-- The stops of a bot's workspace its organization is told of (garam#2902,
-- #2747). garam counts no bot run time (ADR-0326).

-- A notice naming a bot, a stop of its workspace for its egress or for
-- a full disk, kept for the organization of the bot's instance, once
-- each time it is called.
-- name: RecordBotNotice :execrows
INSERT INTO bot_usage_notices (org_grn, period, kind, bot_id, noticed_at)
SELECT org_grn, date_trunc('month', now() AT TIME ZONE 'UTC')::date, sqlc.arg('kind'), sqlc.arg('bot_id'), now()
FROM instances WHERE grn = sqlc.arg('instance_grn');

-- name: CurrentMonth :one
SELECT date_trunc('month', now() AT TIME ZONE 'UTC')::date AS period;

-- name: BotUsageNoticesThisMonth :many
SELECT kind, bot_id, noticed_at FROM bot_usage_notices
WHERE org_grn = $1 AND period = date_trunc('month', now() AT TIME ZONE 'UTC')::date
ORDER BY noticed_at, kind, bot_id;


-- The trusted signers an organization keeps for its clusters
-- (garam-server#45, DECL-17).

-- name: GetTrustPolicy :one
SELECT policy FROM org_trust_policies WHERE org_grn = $1;

-- No row: the instance is gone. A null policy: its organization keeps
-- none.
-- name: GetInstanceTrustPolicy :one
SELECT p.policy
FROM instances i
LEFT JOIN org_trust_policies p ON p.org_grn = i.org_grn
WHERE i.grn = $1;

-- name: PutTrustPolicy :exec
INSERT INTO org_trust_policies (org_grn, policy, updated_at)
VALUES (sqlc.arg('org_grn'), sqlc.arg('policy'), now())
ON CONFLICT (org_grn) DO UPDATE SET policy = EXCLUDED.policy, updated_at = EXCLUDED.updated_at;

-- name: DeleteTrustPolicy :exec
DELETE FROM org_trust_policies WHERE org_grn = $1;

-- Wakes the held polls of every instance of the organization.
-- name: NotifyOrgDeclarations :exec
SELECT pg_notify('garam_bot_declarations', grn) FROM instances WHERE org_grn = $1;

-- What each instance of the organization that reported says of its
-- cluster's TrustPolicy (REP-13).
-- name: ListInstanceTrustPolicies :many
SELECT i.grn, i.name,
       COALESCE(r.report -> 'connector' ->> 'trustPolicyAccess', '')::text AS access,
       (r.report -> 'connector' -> 'trustPolicy')::jsonb AS policy
FROM instances i
JOIN bot_reports r ON r.instance_grn = i.grn
WHERE i.org_grn = $1 AND r.report IS NOT NULL
ORDER BY i.grn;


-- The egress gateway's usage and limit events an instance's connector
-- reported (garam#3103, REP-14). An event is kept once by the instance,
-- its source and its id, and only where it names a Bot declaration
-- placed on the instance (REP-8) whose identifier is a declared bot's;
-- none answers zero rows. A deleted declaration's is kept, since the
-- gateway may tell of it late.

-- name: KeepModelUsage :execrows
INSERT INTO bot_model_usage (instance_grn, source, event_id, org_grn, bot_id, period, at, route, model,
                             requests, input_tokens, output_tokens, refused, limit_kind, retry_after, received_at)
SELECT i.grn, sqlc.arg('source'), sqlc.arg('event_id'), i.org_grn, d.id,
       date_trunc('month', sqlc.arg('at')::timestamptz AT TIME ZONE 'UTC')::date, sqlc.arg('at'),
       sqlc.arg('route'), sqlc.arg('model'), sqlc.arg('requests'), sqlc.arg('input_tokens'),
       sqlc.arg('output_tokens'), sqlc.arg('refused'), sqlc.narg('limit_kind'), sqlc.narg('retry_after'), now()
FROM instances i
JOIN bot_declarations d ON d.instance_grn = i.grn AND d.id = sqlc.arg('bot_id') AND d.kind = 'Bot'
    AND bot_is('grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id, 'declared')
WHERE i.grn = sqlc.arg('instance_grn')
ON CONFLICT (instance_grn, source, event_id) DO NOTHING;

-- name: BotModelUsageThisMonth :many
SELECT bot_id, route, model,
       sum(requests)::bigint AS requests, sum(input_tokens)::bigint AS input_tokens,
       sum(output_tokens)::bigint AS output_tokens, sum(refused)::bigint AS refused,
       count(limit_kind)::bigint AS limits,
       max(at) FILTER (WHERE limit_kind IS NOT NULL)::timestamptz AS last_limit_at
FROM bot_model_usage
WHERE org_grn = $1 AND period = date_trunc('month', now() AT TIME ZONE 'UTC')::date
    AND bot_is('grn:' || grn_id(org_grn) || '/iam/bot/' || bot_id, 'declared')
GROUP BY bot_id, route, model
ORDER BY bot_id, route, model;

-- name: GetDeclaredBotPlace :one
-- The instance a declared bot of the organization is on.
SELECT instance_grn::text FROM placed_bots WHERE org_grn = @org_grn::text AND grn = @grn::text;

-- name: PutDeclaredBotLook :exec
INSERT INTO bot_looks (grn, org_grn, look) VALUES (@grn, @org_grn, @look)
ON CONFLICT (grn) DO UPDATE SET look = EXCLUDED.look;

-- name: GetAnswerer :one
SELECT person_grn FROM bot_answerers WHERE org_grn = $1 AND bot_grn = $2;

-- name: SetAnswerer :exec
INSERT INTO bot_answerers (org_grn, bot_grn, person_grn) VALUES ($1, $2, $3)
ON CONFLICT (org_grn, bot_grn) DO UPDATE SET person_grn = excluded.person_grn;

-- name: ExportAnswerers :many
SELECT a.bot_grn AS key, json_build_object('bot', a.bot_grn, 'person', a.person_grn) AS value
FROM bot_answerers a
WHERE a.org_grn = @org_grn AND a.bot_grn > @after::text
ORDER BY a.bot_grn LIMIT @most;

-- name: DeclarationOfBot :one
-- The live declaration of a cluster's bot, by the bot's own name.
SELECT d.* FROM placed_bots p
JOIN bot_declarations d ON d.instance_grn = p.instance_grn AND d.id = p.id
WHERE p.org_grn = @org_grn AND p.grn = @bot_grn AND NOT d.tombstoned;
