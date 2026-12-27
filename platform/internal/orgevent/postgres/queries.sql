-- name: ListOrgEvents :many
-- A page is reached by the (time, id) of the oldest event held, so events
-- of one instant are neither skipped nor repeated between pages.
SELECT id::text AS id, kind::text AS kind, who_grn::text AS who_grn, who_name::text AS who_name,
       detail::text AS detail, at::timestamptz AS at, bots_left::int AS bots_left,
       mail_id, detail_sealed, key_version::int AS key_version
FROM (
-- What happened in the organization beyond the audit's records, read off
-- the tables that hold it: a member who came in by an invitation is that
-- invitation's event and not a second one.
SELECT ('member:' || m.user_grn)::text AS id, 'member_joined'::text AS kind, m.user_grn::text AS who_grn,
       u.nickname::text AS who_name, m.role::text AS detail, m.created_at::timestamptz AS at, 0 AS bots_left,
       NULL::uuid AS mail_id, NULL::bytea AS detail_sealed, 0 AS key_version
FROM org_members m JOIN users u ON u.grn = m.user_grn
WHERE m.org_grn = @org_grn AND m.created_at <= @before
  AND NOT EXISTS (
      SELECT 1 FROM invitations i
      WHERE i.org_grn = m.org_grn AND i.accepted_by = m.user_grn
  )
UNION ALL
SELECT 'invitation:' || i.id::text, 'invitation_accepted', i.accepted_by, u.nickname, i.role, i.accepted_at, 0, NULL, NULL, 0
FROM invitations i JOIN users u ON u.grn = i.accepted_by
WHERE i.org_grn = @org_grn AND i.accepted_at <= @before
UNION ALL
SELECT 'bot-registered:' || b.grn, 'bot_registered', b.owner_grn, u.nickname, b.name, b.decided_at, 0, NULL, NULL, 0
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.org_grn = @org_grn AND b.decided_at <= @before
UNION ALL
SELECT 'bot-ended:' || b.grn, 'bot_ended', b.owner_grn, u.nickname, b.name, b.ended_at, 0, NULL, NULL, 0
FROM registered_bots b JOIN users u ON u.grn = b.owner_grn
WHERE b.org_grn = @org_grn AND b.ended_at <= @before
UNION ALL
SELECT 'mail:' || k.id::text, 'mail_sent', k.sender_grn, COALESCE(u.nickname, ''), k.subject, k.sent_at, 0, k.id, k.subject_sealed, k.key_version
FROM org_mail k LEFT JOIN users u ON u.grn = k.sender_grn
WHERE k.org_grn = @org_grn AND k.sent_at <= @before
UNION ALL
-- A limit of a model route an org bot's calls reached, as its cluster's
-- egress gateway reported it (garam#3103); its usage minutes are totals,
-- not events. Who is the bot, named by its declaration.
SELECT 'bot-model-limit:' || bu.instance_grn || ':' || bu.source || ':' || bu.event_id, 'bot_model_limit',
       'grn:' || grn_id(bu.org_grn) || '/iam/bot/' || bu.bot_id, bd.name,
       bu.route || ' ' || bu.model || ' ' || bu.limit_kind, bu.at, 0, NULL, NULL, 0
FROM bot_model_usage bu JOIN bot_declarations bd ON bd.id = bu.bot_id
WHERE bu.org_grn = @org_grn AND bu.limit_kind IS NOT NULL AND bu.at <= @before
    AND bot_is('grn:' || grn_id(bu.org_grn) || '/iam/bot/' || bu.bot_id, 'declared')
UNION ALL
SELECT 'installation-ended:' || n.id::text, n.kind, n.owner_grn, n.owner_name, n.app_name, n.at, n.bots_left, NULL, NULL, 0
FROM installation_endings n
WHERE n.org_grn = @org_grn AND n.at <= @before
) e
WHERE e.at < @before OR (e.at = @before AND e.id < @before_id::text)
ORDER BY e.at DESC, e.id DESC
LIMIT @max;

-- name: InsertOrgMail :one
INSERT INTO org_mail (id, org_grn, sender_grn, subject, subject_sealed, body, body_sealed, key_version)
VALUES (@id, @org_grn, @sender_grn, @subject, @subject_sealed, @body, @body_sealed, @key_version)
RETURNING sent_at;

-- name: InsertOrgMailRecipients :one
WITH reached AS (
    INSERT INTO org_mail_recipients (mail_id, user_grn, sent_at)
    SELECT @mail_id::uuid, m.user_grn, @sent_at::timestamptz
    FROM org_members m WHERE m.org_grn = @org_grn AND m.suspended_at IS NULL
    RETURNING 1
)
SELECT count(*) FROM reached;

-- name: ListMyOrgMail :many
SELECT k.id, k.org_grn, o.name AS org_name, k.sender_grn, COALESCE(u.nickname, '') AS sender_name,
       k.subject, k.subject_sealed, k.body, k.body_sealed, k.key_version, k.sent_at
FROM org_mail_recipients r
JOIN org_mail k ON k.id = r.mail_id
JOIN orgs o ON o.grn = k.org_grn
LEFT JOIN users u ON u.grn = k.sender_grn
WHERE r.user_grn = @user_grn
  AND (@org_grn::text = '' OR k.org_grn = @org_grn::text)
  AND NOT (k.org_grn = ANY(@skip::text[]))
  AND (r.sent_at < @before OR (r.sent_at = @before AND k.id::text < @before_id::text))
ORDER BY r.sent_at DESC, k.id DESC
LIMIT @max;
