-- RecordSend writes one send event. Each party's organization is
-- referenced only where garam holds it, so a send naming an
-- organization nobody created is still recorded (ADR-0106). The
-- database's clock stamps it as the statement runs, after the fence's
-- lock wait the transaction may have spent.
-- name: RecordSend :exec
INSERT INTO audit_send_events (
    sender_grn, recipient_grn, sender_org, recipient_org,
    decision, message_id, message_created_at, owner_grn, recorded_at
)
VALUES (
    sqlc.arg('sender_grn'), sqlc.arg('recipient_grn'),
    (SELECT grn FROM orgs WHERE grn = sqlc.arg('sender_org')::text),
    (SELECT grn FROM orgs WHERE grn = sqlc.arg('recipient_org')::text),
    sqlc.arg('decision'), sqlc.narg('message_id'), sqlc.narg('message_created_at'),
    sqlc.narg('owner_grn'), clock_timestamp()
);

-- RecordCredential writes one machine credential event (ADR-0114),
-- stamped by the database's clock.
-- name: RecordCredential :exec
INSERT INTO audit_credential_events (
    subject_grn, org_grn, credential, action, outcome, replay, reason,
    serial, not_before, not_after, owner_grn, device_grn, audience, recorded_at
)
VALUES (
    sqlc.arg('subject_grn'), sqlc.arg('org_grn'), sqlc.arg('credential'), sqlc.arg('action'),
    sqlc.arg('outcome'), sqlc.arg('replay'), sqlc.narg('reason'), sqlc.narg('serial'),
    sqlc.narg('not_before'), sqlc.narg('not_after'), sqlc.narg('owner_grn'), sqlc.narg('device_grn'),
    sqlc.narg('audience'), clock_timestamp()
);

-- ListCredentials pages one subject's events, newest first.
-- name: ListCredentials :many
SELECT id, subject_grn, credential, action, outcome, replay, reason, serial, not_before, not_after, recorded_at
FROM audit_credential_events
WHERE org_grn = sqlc.arg('org_grn') AND subject_grn = sqlc.arg('subject_grn')
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (recorded_at, id) < (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_id')::bigint))
ORDER BY recorded_at DESC, id DESC
LIMIT sqlc.narg('row_limit');

-- ListSends pages the send events naming an organization on either
-- side, newest first (ADR-0201).
-- name: ListSends :many
SELECT id, sender_grn, recipient_grn, decision, message_id, message_created_at, owner_grn, recorded_at
FROM audit_send_events
WHERE (sender_org = sqlc.arg('org_grn') OR recipient_org = sqlc.arg('org_grn'))
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (recorded_at, id) < (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_id')::bigint))
ORDER BY recorded_at DESC, id DESC
LIMIT sqlc.narg('row_limit');

-- ListChanges pages an organization's change events, newest first
-- (ADR-0201).
-- name: ListChanges :many
SELECT old_id::bigint AS id, item::text AS subject_grn, event::text AS change,
    coalesce(before ->> 'role', '')::text AS role_before, coalesce(after ->> 'role', '')::text AS role_after, at AS recorded_at
FROM org_changes
WHERE org_grn = sqlc.arg('org_grn')
  AND event IN ('org_created', 'member_added', 'member_removed', 'member_role_changed', 'member_suspended', 'member_resumed')
  AND (sqlc.narg('after_at')::timestamptz IS NULL
       OR (at, old_id) < (sqlc.narg('after_at')::timestamptz, sqlc.arg('after_id')::bigint))
ORDER BY at DESC, old_id DESC
LIMIT sqlc.narg('row_limit');

-- What an organization's own file has of these tables, a page at a time:
-- each row as the JSON it is there. Programs read these names
-- (orgexport.FormatVersion).

-- A change is a line of the access log (garam's AccessLogLine), with no
-- word of the sign-in it was made in. What is of a kind that a company's
-- data has not is left without its name (ADR-0479 decision 5).
-- name: ExportChanges :many
SELECT c.id::text AS key, json_strip_nulls(json_build_object('id', 'change-' || c.id, 'at', c.at,
    'who', json_build_object('kind', c.actor_kind, 'grn', c.actor_grn, 'name', actor.nickname),
    'owner', CASE WHEN c.owner_grn IS NOT NULL THEN json_build_object('grn', c.owner_grn, 'name', owner.nickname) END,
    'askedBy', CASE WHEN c.asked_by IS NOT NULL THEN (SELECT json_agg(json_build_object('grn', a.who, 'name', u.nickname) ORDER BY a.place)
        FROM unnest(c.asked_by) WITH ORDINALITY AS a (who, place) LEFT JOIN users u ON u.grn = a.who) END,
    'kind', c.kind, 'event', coalesce(c.operation, c.event),
    'item', CASE WHEN c.item IS NOT NULL THEN json_build_object('grn', c.item,
        'name', CASE WHEN c.kind NOT IN ('apps', 'clusters', 'products', 'mail') THEN coalesce(item.nickname, c.item_name) END) END,
    'member', CASE WHEN c.member_grn IS NOT NULL THEN json_build_object('grn', c.member_grn, 'name', member.nickname) END,
    'result', 'allowed', 'changed', c.changed,
    'before', (SELECT json_object_agg(v.key, CASE v.key WHEN 'place' THEN jsonb_build_object('grn', v.value) ELSE v.value END)
        FROM jsonb_each(c.before) v WHERE v.key <> 'name' OR c.kind NOT IN ('apps', 'clusters', 'products', 'mail')),
    'after', (SELECT json_object_agg(v.key, CASE v.key WHEN 'place' THEN jsonb_build_object('grn', v.value) ELSE v.value END)
        FROM jsonb_each(c.after) v WHERE v.key <> 'name' OR c.kind NOT IN ('apps', 'clusters', 'products', 'mail')),
    'turn', CASE WHEN c.turn_start IS NOT NULL THEN json_build_object('start', c.turn_start, 'outsideContent', coalesce(c.turn_outside, false)) END,
    'undoneBy', 'change-' || c.undone_by, 'undoable', false)) AS value
FROM org_changes c
LEFT JOIN users actor ON actor.grn = c.actor_grn LEFT JOIN users owner ON owner.grn = c.owner_grn
LEFT JOIN users item ON item.grn = c.item LEFT JOIN users member ON member.grn = c.member_grn
WHERE c.org_grn = @org_grn AND c.id > coalesce(nullif(@after::text, ''), '0')::bigint
ORDER BY c.id LIMIT @most;

-- name: ExportConnectionCalls :many
SELECT t.id::text AS key, json_strip_nulls(json_build_object('id', t.id, 'at', t.at, 'connection', t.connection, 'bot', t.bot_grn,
    'cluster', t.instance_grn, 'sandboxNamespace', t.sandbox_namespace, 'sandboxName', t.sandbox_name,
    'sandboxUid', t.sandbox_uid, 'outcome', t.outcome)) AS value
FROM audit_connection_tokens t
WHERE t.org_grn = @org_grn AND t.id > coalesce(nullif(@after::text, ''), '0')::bigint
ORDER BY t.id LIMIT @most;

-- What a bot called of a connection, with no argument and no answer.
-- name: ExportBotConnectionCalls :many
SELECT t.call_id::text AS key, json_strip_nulls(json_build_object('id', t.call_id, 'at', t.at, 'changedAt', t.changed_at, 'bot', t.bot_grn,
    'connection', t.connection, 'provider', t.provider, 'tool', t.tool, 'reads', t.reads,
    'askedBy', (SELECT json_agg(json_build_object('grn', a.who, 'name', u.nickname) ORDER BY a.place)
        FROM unnest(t.askers) WITH ORDINALITY AS a (who, place) LEFT JOIN users u ON u.grn = a.who),
    'allowedBy', CASE WHEN t.allowed_by IS NOT NULL THEN json_build_object('grn', t.allowed_by, 'name', allower.nickname) END,
    'outcome', t.outcome, 'reason', t.reason)) AS value
FROM audit_connection_calls t
LEFT JOIN users allower ON allower.grn = t.allowed_by
WHERE t.org_grn = @org_grn
    AND t.call_id > coalesce(nullif(@after::text, ''), '00000000-0000-0000-0000-000000000000')::uuid
ORDER BY t.call_id LIMIT @most;

-- name: ExportCredentials :many
SELECT e.id::text AS key, json_strip_nulls(json_build_object('id', e.id, 'at', e.recorded_at, 'subject', e.subject_grn, 'owner', e.owner_grn,
    'credential', e.credential, 'action', e.action, 'outcome', e.outcome, 'replay', e.replay, 'reason', e.reason, 'serial', e.serial,
    'notBefore', e.not_before, 'notAfter', e.not_after, 'audience', e.audience)) AS value
FROM audit_credential_events e
WHERE e.org_grn = @org_grn AND e.id > coalesce(nullif(@after::text, ''), '0')::bigint
ORDER BY e.id LIMIT @most;
