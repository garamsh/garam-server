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
