-- An agent is a bot (ADR-0203 decision 1): every stored
-- `grn:<org>/iam/agent/<id>` becomes `grn:<org>/iam/bot/<id>`, every
-- `iam:agent.*` and `iam:agent-template.*` operation its `bot` name,
-- and the type checks name `bot`, so an `iam/agent` GRN is refused from
-- here on. Table, column and index names keep `agent`: they move with
-- the package merge (ADR-0203 decision 4), which rewrites the queries
-- that name them.
--
-- golang-migrate runs this file as one transaction. A rewritten value
-- matches none of the patterns, so a run after a failed one starts over
-- and a run after a rollback changes nothing, as 000095 does. There is
-- no down file: an `agent` GRN is what this refuses.

-- Only a whole GRN is rewritten, so free text naming one is left as
-- it was written.
CREATE OR REPLACE FUNCTION pg_temp.bot_grn(value text) RETURNS text AS $$
    SELECT regexp_replace(value, '^(grn:[^/]*)/iam/agent/', '\1/iam/bot/')
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION pg_temp.bot_action(value text) RETURNS text AS $$
    SELECT regexp_replace(value, '^iam:agent(-template)?\.', 'iam:bot\1.')
$$ LANGUAGE sql IMMUTABLE;

-- One identifier names one bot (ADR-0203 decision 4): an agent record
-- and a declaration of one organization holding the same one refuse
-- the rename, rather than merging two bots into one GRN.
DO $$
DECLARE
    taken text;
BEGIN
    SELECT a.grn INTO taken
    FROM agents a
    JOIN bot_declarations d
      ON d.id = grn_id(a.grn) AND grn_org(d.instance_grn) = grn_org(a.grn)
    LIMIT 1;
    IF taken IS NOT NULL THEN
        RAISE EXCEPTION 'agent record % and a bot declaration hold one identifier', taken
            USING ERRCODE = 'unique_violation';
    END IF;
END
$$;

-- The checks were NOT VALID and stay so: a row written before one held
-- is not read again here.
-- The checks that name the type or the operations, and the keys an
-- agent's GRN is referenced by, which cascade no update, are dropped
-- for the rewrite and restated after it.
ALTER TABLE agents DROP CONSTRAINT IF EXISTS agents_grn_ownership;
ALTER TABLE agent_watches DROP CONSTRAINT IF EXISTS agent_watches_agent_service_type;
ALTER TABLE agent_enrollments DROP CONSTRAINT IF EXISTS agent_enrollments_ownership;
ALTER TABLE operator_delegations DROP CONSTRAINT IF EXISTS operator_delegations_operations;
ALTER TABLE operation_authorities
    DROP CONSTRAINT IF EXISTS operation_authorities_operation,
    DROP CONSTRAINT IF EXISTS operation_authorities_assignment,
    DROP CONSTRAINT IF EXISTS operation_authorities_request_target,
    DROP CONSTRAINT IF EXISTS operation_authorities_destination;
ALTER TABLE policy_outbox DROP CONSTRAINT IF EXISTS policy_outbox_entity_type_check;

ALTER TABLE agent_assignments DROP CONSTRAINT IF EXISTS agent_assignments_agent_grn_fkey;
ALTER TABLE agent_executions DROP CONSTRAINT IF EXISTS agent_executions_agent_grn_fkey;
ALTER TABLE agent_activations DROP CONSTRAINT IF EXISTS agent_activations_agent_grn_fkey;
ALTER TABLE agent_recoveries DROP CONSTRAINT IF EXISTS agent_recoveries_agent_grn_fkey;
ALTER TABLE agent_managed_creations DROP CONSTRAINT IF EXISTS agent_managed_creations_agent_grn_fkey;
ALTER TABLE agent_tokens DROP CONSTRAINT IF EXISTS agent_tokens_agent_grn_fkey;
ALTER TABLE agent_supervisors DROP CONSTRAINT IF EXISTS agent_supervisors_agent_grn_fkey;
ALTER TABLE agent_enrollment_approvals
    DROP CONSTRAINT IF EXISTS agent_enrollment_approvals_agent_grn_fkey,
    DROP CONSTRAINT IF EXISTS agent_enrollment_approvals_replaced_agent_grn_fkey;

-- The feed names a renamed agent as the `Iam::Bot` the policy service
-- now holds it as (policy/migrations/000005). A mark still waiting is
-- moved rather than dropped, so its change is still delivered.
UPDATE policy_outbox
SET entity_type = 'Iam::Bot', entity_id = pg_temp.bot_grn(entity_id)
WHERE entity_type = 'Iam::Agent';

DO $$
BEGIN
    EXECUTE replace(replace(pg_get_functiondef('policy_outbox_track()'::regprocedure),
        '''Iam::Agent''', '''Iam::Bot'''),
        'WHEN ''agent'' THEN', 'WHEN ''bot'' THEN');
    EXECUTE replace(pg_get_functiondef('policy_entity_state(text, text)'::regprocedure),
        '''Iam::Agent''', '''Iam::Bot''');
END
$$;

-- Every column that holds a principal's or a resource's GRN, and so may
-- hold an agent's.
DO $$
DECLARE
    target record;
BEGIN
    FOR target IN
        SELECT * FROM (VALUES
            ('agents', 'grn'),
            ('agent_executions', 'agent_grn'),
            ('agent_assignments', 'agent_grn'),
            ('agent_assignments', 'assignee_grn'),
            ('agent_activations', 'agent_grn'),
            ('agent_activations', 'audience_grn'),
            ('agent_recoveries', 'agent_grn'),
            ('agent_managed_creations', 'agent_grn'),
            ('agent_managed_creations', 'audience_grn'),
            ('agent_managed_creations', 'controller_grn'),
            ('agent_enrollment_approvals', 'agent_grn'),
            ('agent_enrollment_approvals', 'replaced_agent_grn'),
            ('agent_enrollment_approvals', 'assignee_grn'),
            ('agent_enrollment_approvals', 'expected_assignee_grn'),
            ('agent_enrollment_approvals', 'audience_grn'),
            ('agent_enrollments', 'agent_grn'),
            ('agent_enrollments', 'supervisor_grn'),
            ('agent_enrollments', 'expected_assignee_grn'),
            ('agent_enrollments', 'approved_by'),
            ('agent_supervisors', 'agent_grn'),
            ('agent_tokens', 'agent_grn'),
            ('agent_tokens', 'assignee_grn'),
            ('agent_tokens', 'audience_grn'),
            ('agent_watches', 'agent_grn'),
            ('audit_change_events', 'subject_grn'),
            ('audit_credential_events', 'subject_grn'),
            ('audit_send_events', 'sender_grn'),
            ('audit_send_events', 'recipient_grn'),
            ('group_members', 'member_grn'),
            ('project_members', 'member_grn'),
            ('installations', 'created_by'),
            ('instances', 'created_by'),
            ('invitations', 'created_by'),
            ('invitations', 'accepted_by'),
            ('machine_authentication_evidence', 'caller_grn'),
            ('messages', 'sender_grn'),
            ('messages', 'recipient_grn'),
            ('messages', 'claim_holder'),
            ('operation_authorities', 'actor_grn'),
            ('operation_authorities', 'target_grn'),
            ('operation_authorities', 'assignee_grn'),
            ('operation_authorities', 'destination_grn'),
            ('operator_delegations', 'granted_by'),
            ('operator_keys', 'issued_by'),
            ('operators', 'registered_by'),
            ('operators', 'manager_grn')
        ) AS columns (table_name, column_name)
    LOOP
        EXECUTE format(
            'UPDATE %1$I SET %2$I = pg_temp.bot_grn(%2$I) WHERE %2$I ~ ''^grn:[^/]*/iam/agent/''',
            target.table_name, target.column_name);
    END LOOP;
END
$$;

-- `requested_actions`, `fixed_policies` and `accepted_actions` hold
-- action names as `operations` does, and `review_actions` holds the
-- actions an undecided submission asks for.
UPDATE apps
SET issuer_audiences = ARRAY(SELECT pg_temp.bot_grn(a) FROM unnest(issuer_audiences) WITH ORDINALITY AS u (a, n) ORDER BY n),
    requested_actions = ARRAY(SELECT DISTINCT pg_temp.bot_action(a) FROM unnest(requested_actions) AS a),
    fixed_policies = ARRAY(SELECT DISTINCT pg_temp.bot_action(a) FROM unnest(fixed_policies) AS a)
WHERE EXISTS (SELECT 1 FROM unnest(issuer_audiences) AS a WHERE a ~ '^grn:[^/]*/iam/agent/')
   OR EXISTS (SELECT 1 FROM unnest(requested_actions) AS a WHERE a ~ '^iam:agent')
   OR EXISTS (SELECT 1 FROM unnest(fixed_policies) AS a WHERE a ~ '^iam:agent');

-- A submission in flight holds action names too. It is NULL where no
-- submission is open, and the review-whole check pairs it with
-- review_bot_hosting, so a row it is NULL on keeps its NULL rather
-- than gaining an empty array.
UPDATE apps
SET review_actions = ARRAY(SELECT DISTINCT pg_temp.bot_action(a) FROM unnest(review_actions) AS a)
WHERE review_actions IS NOT NULL
  AND EXISTS (SELECT 1 FROM unnest(review_actions) AS a WHERE a ~ '^iam:agent');

-- An installation holds the actions its owner accepted, each as a
-- permit.
UPDATE installations
SET accepted_actions = ARRAY(SELECT DISTINCT pg_temp.bot_action(a) FROM unnest(accepted_actions) AS a)
WHERE EXISTS (SELECT 1 FROM unnest(accepted_actions) AS a WHERE a ~ '^iam:agent');

-- `iam:agent.read` and `iam:bot.read` become one name, so an array
-- holding both keeps one.
UPDATE operator_delegations
SET operations = ARRAY(SELECT DISTINCT pg_temp.bot_action(o) FROM unnest(operations) AS o)
WHERE EXISTS (SELECT 1 FROM unnest(operations) AS o WHERE o ~ '^iam:agent');

UPDATE operation_authorities
SET operation = pg_temp.bot_action(operation)
WHERE operation ~ '^iam:agent';

ALTER TABLE agents ADD CONSTRAINT agents_grn_ownership
    CHECK (grn_service(grn) = 'iam' AND grn_type(grn) = 'bot'
       AND grn_org(grn) = grn_id(org_grn) AND grn_org(grn) <> '') NOT VALID;
ALTER TABLE agent_watches ADD CONSTRAINT agent_watches_agent_service_type
    CHECK (grn_service(agent_grn) = 'iam' AND grn_type(agent_grn) = 'bot') NOT VALID;
ALTER TABLE agent_enrollments ADD CONSTRAINT agent_enrollments_ownership
    CHECK (grn_service(agent_grn) = 'iam' AND grn_type(agent_grn) = 'bot'
       AND grn_service(supervisor_grn) = 'iam' AND grn_type(supervisor_grn) = 'supervisor'
       AND grn_org(agent_grn) = grn_id(org_grn)
       AND grn_org(supervisor_grn) = grn_id(org_grn)
       AND grn_org(agent_grn) <> '') NOT VALID;
ALTER TABLE operator_delegations ADD CONSTRAINT operator_delegations_operations
    CHECK (cardinality(operations) BETWEEN 1 AND 10
       AND operations <@ ARRAY['iam:bot.create', 'iam:bot.configure', 'iam:bot.activate',
                               'iam:bot.recover', 'iam:bot-template.read',
                               'iam:bot-template.publish', 'iam:execution-profile.read',
                               'iam:bot.execution-read', 'iam:operator.read',
                               'iam:bot.replace']) NOT VALID;
ALTER TABLE operation_authorities
    ADD CONSTRAINT operation_authorities_operation
        CHECK (operation IN ('iam:bot.create', 'iam:bot.configure', 'iam:bot.recover',
                             'iam:bot-template.read', 'iam:bot-template.publish',
                             'iam:execution-profile.read', 'iam:bot.execution-read',
                             'iam:operator.read', 'iam:bot.replace')) NOT VALID,
    ADD CONSTRAINT operation_authorities_assignment
        CHECK ((operation IN ('iam:bot.configure', 'iam:bot.recover',
                              'iam:bot.execution-read', 'iam:bot.replace'))
                   = (assignee_grn IS NOT NULL)
           AND (assignee_grn IS NULL) = (assignment_epoch IS NULL)) NOT VALID,
    ADD CONSTRAINT operation_authorities_request_target
        CHECK ((operation IN ('iam:bot-template.read', 'iam:bot-template.publish',
                              'iam:execution-profile.read', 'iam:bot.execution-read',
                              'iam:operator.read'))
                   = (request_target IS NOT NULL)
           AND (request_target IS NULL
                OR char_length(request_target) BETWEEN 1 AND 2048)) NOT VALID,
    ADD CONSTRAINT operation_authorities_destination
        CHECK ((operation = 'iam:bot.replace') = (destination_grn IS NOT NULL)) NOT VALID;
ALTER TABLE policy_outbox ADD CONSTRAINT policy_outbox_entity_type_check
    CHECK (entity_type IN ('Iam::Org', 'Iam::OrgMembers', 'Iam::Team', 'Iam::Project',
                           'Iam::User', 'Iam::Bot', 'Iam::Operator', 'Iam::RoleLink',
                           'Iam::ScopedRoleLink', 'Iam::Supervisor', 'Iam::Installation',
                           'Iam::Instance'));

ALTER TABLE agent_assignments ADD CONSTRAINT agent_assignments_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agents (grn) ON DELETE CASCADE;
ALTER TABLE agent_executions ADD CONSTRAINT agent_executions_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agents (grn) ON DELETE CASCADE;
ALTER TABLE agent_activations ADD CONSTRAINT agent_activations_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;
ALTER TABLE agent_recoveries ADD CONSTRAINT agent_recoveries_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;
ALTER TABLE agent_managed_creations ADD CONSTRAINT agent_managed_creations_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;
ALTER TABLE agent_tokens ADD CONSTRAINT agent_tokens_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;
ALTER TABLE agent_supervisors ADD CONSTRAINT agent_supervisors_agent_grn_fkey
    FOREIGN KEY (agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;
ALTER TABLE agent_enrollment_approvals
    ADD CONSTRAINT agent_enrollment_approvals_agent_grn_fkey
        FOREIGN KEY (agent_grn) REFERENCES agent_managed_creations (agent_grn) ON DELETE CASCADE,
    ADD CONSTRAINT agent_enrollment_approvals_replaced_agent_grn_fkey
        FOREIGN KEY (replaced_agent_grn) REFERENCES agent_executions (agent_grn) ON DELETE CASCADE;

-- From here, neither an agent record nor a declaration is created
-- under an identifier the other holds in its organization. The
-- platform checks the same before it writes a declaration; this holds
-- it for two writers at once, each waiting on a lock the identifier
-- names.
CREATE OR REPLACE FUNCTION bot_identifier_free(p_org text, p_id text) RETURNS void AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('bot ' || p_org || '/' || p_id, 0));
    IF EXISTS (SELECT 1 FROM agents WHERE grn_org(grn) = p_org AND grn_id(grn) = p_id)
       AND EXISTS (SELECT 1 FROM bot_declarations
                   WHERE grn_org(instance_grn) = p_org AND id = p_id) THEN
        RAISE EXCEPTION 'bot % of % is held by an agent record and a declaration', p_id, p_org
            USING ERRCODE = 'unique_violation';
    END IF;
END
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION bot_identifier_held() RETURNS trigger AS $$
BEGIN
    IF TG_TABLE_NAME = 'agents' THEN
        PERFORM bot_identifier_free(grn_org(NEW.grn), grn_id(NEW.grn));
    ELSE
        PERFORM bot_identifier_free(grn_org(NEW.instance_grn), NEW.id);
    END IF;
    RETURN NULL;
END
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS agents_bot_identifier ON agents;
CREATE CONSTRAINT TRIGGER agents_bot_identifier
    AFTER INSERT OR UPDATE OF grn ON agents
    FOR EACH ROW EXECUTE FUNCTION bot_identifier_held();
DROP TRIGGER IF EXISTS bot_declarations_bot_identifier ON bot_declarations;
CREATE CONSTRAINT TRIGGER bot_declarations_bot_identifier
    AFTER INSERT OR UPDATE OF id, instance_grn ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_identifier_held();
