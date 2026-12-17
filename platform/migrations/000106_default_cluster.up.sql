-- The default bot cluster is one instance in each organization, of a
-- platform app installed automatically with the fixed policy
-- iam:bot.host (ADR-0246 decisions 1 and 2). The app is beside
-- garam-bot-connector and not that app, so an organization's own
-- installation of the connector stays its own.
INSERT INTO apps (grn, slug, org_grn, name, description, visibility, requested_actions,
                  requests_bot_hosting, instances, delivery, machine_operations,
                  automatic_install, fixed_policies)
VALUES ('grn:root/iam/app/garam-default-cluster', 'garam-default-cluster', NULL,
        'garam default cluster',
        'The bot cluster garam runs for every organization.',
        'public', '{}', true, 'one', 'pull',
        ARRAY['GET /cluster-connection/v1alpha1/clusters/self/declarations',
              'POST /cluster-connection/v1alpha1/clusters/self/reports'],
        true, ARRAY['iam:bot.host']);

-- Every organization that exists holds the installation over the
-- whole of it and one metered instance, as CreateOrg writes them for
-- a new one.
INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at)
SELECT 'grn:' || grn_id(o.grn) || '/iam/installation/' || a.slug, o.grn, a.grn,
       'organization', a.grn, now()
FROM orgs AS o CROSS JOIN apps AS a
WHERE a.slug = 'garam-default-cluster' AND grn_id(o.grn) <> '';

INSERT INTO instances (grn, org_grn, installation_grn, created_by, created_at, name, description, kind, metered)
SELECT 'grn:' || grn_id(i.org_grn) || '/iam/instance/' || substr(replace(gen_random_uuid()::text, '-', ''), 1, 16),
       i.org_grn, i.grn, i.created_by, now(), 'default cluster',
       'The bot cluster garam runs for every organization.', '', true
FROM installations AS i
WHERE i.app_grn = 'grn:root/iam/app/garam-default-cluster';
