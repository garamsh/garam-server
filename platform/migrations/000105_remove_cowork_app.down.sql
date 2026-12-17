-- Restores the cowork app as 000097 wrote it, and its installation in
-- every organization. Keys registered for it and instances of its
-- installations are not restored: they were deleted with the app.
-- The slug stayed reserved when the app went (000099); the app takes it
-- back.
DELETE FROM app_slugs WHERE slug = 'cowork';

INSERT INTO apps (grn, slug, org_grn, name, description, visibility, requested_actions,
                  requests_bot_hosting, instances, delivery, machine_operations,
                  issuer_audiences, automatic_install, introspects_own, fixed_policies)
VALUES ('grn:root/iam/app/cowork', 'cowork', NULL, 'cowork',
        'Workspaces for people and agents: channels, pages, tasks and messages.',
        'public', '{}', false, 'none', 'pull',
        ARRAY['GET /identity', 'POST /messages', 'GET /messages/{message}'],
        ARRAY['policy'], true, false, ARRAY['iam:message.send']);

INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
SELECT 'grn:' || grn_id(o.grn) || '/iam/installation/cowork', o.grn, a.grn,
       'organization', 'grn:root/iam/app/cowork', now()
FROM orgs AS o CROSS JOIN apps AS a
WHERE a.grn = 'grn:root/iam/app/cowork' AND grn_id(o.grn) <> '';
