-- The agent tables say bot (#2159, ADR-0203 decision 4): 000100
-- rewrote the stored GRNs and kept the table, column, index, trigger and
-- function names; this renames them, so the queries the merged bot
-- package runs name what it names. `agent_tokens` becomes
-- `bot_access_tokens`, since `bot_tokens` already holds the tokens a
-- connector exchanges for its bots.
--
-- golang-migrate runs this file as one transaction.

-- Triggers on a renamed function are dropped and restated over it.
DROP TRIGGER operators_hold_agent_tokens ON operators;
DROP TRIGGER agents_state_since ON agents;

-- Tables and the sequence of one of them.
ALTER TABLE agent_watches RENAME TO bot_watches;
ALTER TABLE agents RENAME TO bots;
ALTER TABLE agent_executions RENAME TO bot_executions;
ALTER TABLE agent_activations RENAME TO bot_activations;
ALTER TABLE agent_managed_creations RENAME TO bot_managed_creations;
ALTER TABLE agent_assignments RENAME TO bot_assignments;
ALTER TABLE agent_recoveries RENAME TO bot_recoveries;
ALTER TABLE agent_supervisors RENAME TO bot_supervisors;
ALTER TABLE agent_tokens RENAME TO bot_access_tokens;
ALTER TABLE agent_enrollments RENAME TO bot_enrollments;
ALTER TABLE agent_enrollment_approvals RENAME TO bot_enrollment_approvals;
ALTER TABLE agent_events RENAME TO bot_events;
ALTER SEQUENCE agent_events_id_seq RENAME TO bot_events_id_seq;

-- Columns.
ALTER TABLE bot_assignments RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_watches RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_executions RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_activations RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_recoveries RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_managed_creations RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_enrollments RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_supervisors RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_access_tokens RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_enrollment_approvals RENAME COLUMN agent_grn TO bot_grn;
ALTER TABLE bot_enrollment_approvals RENAME COLUMN replaced_agent_grn TO replaced_bot_grn;
ALTER TABLE bot_events RENAME COLUMN agent_grn TO bot_grn;

-- Constraints, with the index each key or unique one is backed by.
ALTER TABLE bots RENAME CONSTRAINT agents_provisioning_state_check TO bots_provisioning_state_check;
ALTER TABLE bots RENAME CONSTRAINT agents_runtime_state_check TO bots_runtime_state_check;
ALTER TABLE bots RENAME CONSTRAINT agents_pkey TO bots_pkey;
ALTER TABLE bots RENAME CONSTRAINT agents_org_grn_fkey TO bots_org_grn_fkey;
ALTER TABLE bot_assignments RENAME CONSTRAINT agent_assignments_epoch_check TO bot_assignments_epoch_check;
ALTER TABLE bot_assignments RENAME CONSTRAINT agent_assignments_pkey TO bot_assignments_pkey;
ALTER TABLE bot_watches RENAME CONSTRAINT agent_watches_pkey TO bot_watches_pkey;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_token_is_whole TO bot_executions_token_is_whole;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_current_is_latest TO bot_executions_current_is_latest;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_pkey TO bot_executions_pkey;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_request_id_check TO bot_activations_request_id_check;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_generation_check TO bot_activations_generation_check;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_epoch_check TO bot_activations_epoch_check;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_token_version_check TO bot_activations_token_version_check;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_ended_reason_check TO bot_activations_ended_reason_check;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_end_is_whole TO bot_activations_end_is_whole;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_pkey TO bot_activations_pkey;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_request_once TO bot_activations_request_once;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_generation_once TO bot_activations_generation_once;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_replaces_activation_id_fkey TO bot_activations_replaces_activation_id_fkey;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_activation_fk TO bot_executions_activation_fk;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_latest_activation_fk TO bot_executions_latest_activation_fk;
ALTER TABLE bot_recoveries RENAME CONSTRAINT agent_recoveries_request_id_check TO bot_recoveries_request_id_check;
ALTER TABLE bot_recoveries RENAME CONSTRAINT agent_recoveries_body_sha256_check TO bot_recoveries_body_sha256_check;
ALTER TABLE bot_recoveries RENAME CONSTRAINT agent_recoveries_pkey TO bot_recoveries_pkey;
ALTER TABLE bot_recoveries RENAME CONSTRAINT agent_recoveries_reference_once TO bot_recoveries_reference_once;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_request_id_check TO bot_managed_creations_request_id_check;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_epoch_check TO bot_managed_creations_epoch_check;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_pkey TO bot_managed_creations_pkey;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_reference_once TO bot_managed_creations_reference_once;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_request_once TO bot_managed_creations_request_once;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_host_name_check TO bot_enrollments_host_name_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_expected_epoch_check TO bot_enrollments_expected_epoch_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_request_id_check TO bot_enrollments_request_id_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_secret_sha256_check TO bot_enrollments_secret_sha256_check;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_enrollment_id_fkey TO bot_supervisors_enrollment_id_fkey;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_request_sha256_check TO bot_enrollments_request_sha256_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_epoch_check TO bot_enrollments_epoch_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_replacement_is_whole TO bot_enrollments_replacement_is_whole;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_spent_once TO bot_enrollments_spent_once;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_pkey TO bot_enrollments_pkey;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_supervisor_grn_key TO bot_enrollments_supervisor_grn_key;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_secret_sha256_key TO bot_enrollments_secret_sha256_key;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_request TO bot_enrollments_request;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_org_grn_fkey TO bot_enrollments_org_grn_fkey;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_host_name_check TO bot_supervisors_host_name_check;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_pkey TO bot_supervisors_pkey;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_enrollment_id_key TO bot_supervisors_enrollment_id_key;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_epoch_check TO bot_access_tokens_epoch_check;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_pkey TO bot_access_tokens_pkey;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_serial_key TO bot_access_tokens_serial_key;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_admitted_epoch_check TO bot_enrollment_approvals_admitted_epoch_check;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_serial_check TO bot_access_tokens_serial_check;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_audience_registered TO bot_access_tokens_audience_registered;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_request_id_check TO bot_enrollment_approvals_request_id_check;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_placement_check TO bot_enrollment_approvals_placement_check;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_pkey TO bot_enrollment_approvals_pkey;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_request TO bot_enrollment_approvals_request;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_reference TO bot_enrollment_approvals_reference;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_agent TO bot_enrollment_approvals_bot;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_expected_epoch_check TO bot_enrollment_approvals_expected_epoch_check;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_replacement_is_whole TO bot_enrollment_approvals_replacement_is_whole;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_admission_is_whole TO bot_enrollment_approvals_admission_is_whole;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_placement_check TO bot_enrollments_placement_check;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_replaced_activation_is_spent TO bot_enrollments_replaced_activation_is_spent;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_consumption_is_whole TO bot_enrollments_consumption_is_whole;
ALTER TABLE bots RENAME CONSTRAINT agents_name_check TO bots_name_check;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_name_check TO bot_managed_creations_name_check;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_name_check TO bot_enrollment_approvals_name_check;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_replacement_keeps_name TO bot_enrollment_approvals_replacement_keeps_name;
ALTER TABLE bot_assignments RENAME CONSTRAINT agent_assignments_assignee_service_type TO bot_assignments_assignee_service_type;
ALTER TABLE bot_assignments RENAME CONSTRAINT agent_assignments_same_org TO bot_assignments_same_org;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_ownership TO bot_supervisors_ownership;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_audience_service_type TO bot_access_tokens_audience_service_type;
ALTER TABLE bots RENAME CONSTRAINT agents_grn_ownership TO bots_grn_ownership;
ALTER TABLE bot_watches RENAME CONSTRAINT agent_watches_agent_service_type TO bot_watches_bot_service_type;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_ownership TO bot_enrollments_ownership;
ALTER TABLE bot_assignments RENAME CONSTRAINT agent_assignments_agent_grn_fkey TO bot_assignments_bot_grn_fkey;
ALTER TABLE bot_executions RENAME CONSTRAINT agent_executions_agent_grn_fkey TO bot_executions_bot_grn_fkey;
ALTER TABLE bot_activations RENAME CONSTRAINT agent_activations_agent_grn_fkey TO bot_activations_bot_grn_fkey;
ALTER TABLE bot_recoveries RENAME CONSTRAINT agent_recoveries_agent_grn_fkey TO bot_recoveries_bot_grn_fkey;
ALTER TABLE bot_managed_creations RENAME CONSTRAINT agent_managed_creations_agent_grn_fkey TO bot_managed_creations_bot_grn_fkey;
ALTER TABLE bot_access_tokens RENAME CONSTRAINT agent_tokens_agent_grn_fkey TO bot_access_tokens_bot_grn_fkey;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_agent_grn_fkey TO bot_supervisors_bot_grn_fkey;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_agent_grn_fkey TO bot_enrollment_approvals_bot_grn_fkey;
ALTER TABLE bot_enrollment_approvals RENAME CONSTRAINT agent_enrollment_approvals_replaced_agent_grn_fkey TO bot_enrollment_approvals_replaced_bot_grn_fkey;
ALTER TABLE bots RENAME CONSTRAINT agents_bot_identifier TO bots_bot_identifier;
ALTER TABLE bot_events RENAME CONSTRAINT agent_events_kind_check TO bot_events_kind_check;
ALTER TABLE bot_events RENAME CONSTRAINT agent_events_pkey TO bot_events_pkey;
ALTER TABLE bot_events RENAME CONSTRAINT agent_events_agent_grn_fkey TO bot_events_bot_grn_fkey;
ALTER TABLE bot_enrollments RENAME CONSTRAINT agent_enrollments_bot_request_id_fkey TO bot_enrollments_bot_request_id_fkey;
ALTER TABLE bot_supervisors RENAME CONSTRAINT agent_supervisors_isolation_check TO bot_supervisors_isolation_check;

-- Indexes no constraint names.
ALTER INDEX agent_watches_live_idx RENAME TO bot_watches_live_idx;
ALTER INDEX agents_org_idx RENAME TO bots_org_idx;
ALTER INDEX agent_enrollments_agent_idx RENAME TO bot_enrollments_bot_idx;
ALTER INDEX agent_supervisors_current_idx RENAME TO bot_supervisors_current_idx;
ALTER INDEX agent_tokens_agent_grn_issued_at_idx RENAME TO bot_access_tokens_bot_grn_issued_at_idx;
ALTER INDEX agent_tokens_audience_grn_idx RENAME TO bot_access_tokens_audience_grn_idx;
ALTER INDEX agent_events_agent_idx RENAME TO bot_events_bot_idx;
ALTER INDEX agent_enrollments_bot_request_idx RENAME TO bot_enrollments_bot_request_idx;

-- Triggers whose function keeps its name.
ALTER TRIGGER policy_outbox_agents ON bots RENAME TO policy_outbox_bots;
ALTER TRIGGER policy_outbox_agent_supervisors ON bot_supervisors RENAME TO policy_outbox_bot_supervisors;
ALTER TRIGGER policy_outbox_agent_assignments ON bot_assignments RENAME TO policy_outbox_bot_assignments;
ALTER TRIGGER agents_bot_identifier ON bots RENAME TO bots_bot_identifier;

-- Functions: a function's body names the tables it reads, and is
-- not rewritten by a table's rename.
DROP FUNCTION operators_hold_agent_tokens();
CREATE OR REPLACE FUNCTION operators_hold_bot_access_tokens()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    PERFORM 1 FROM bot_access_tokens WHERE audience_grn = OLD.grn ORDER BY token_hash FOR UPDATE;
    RETURN OLD;
END;
$function$;

CREATE OR REPLACE FUNCTION orgs_hold_before_cascade()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    PERFORM 1 FROM bot_executions e JOIN bots a ON a.grn = e.bot_grn
        WHERE a.org_grn = OLD.grn ORDER BY e.bot_grn COLLATE "C" FOR UPDATE OF e;
    PERFORM 1 FROM operators WHERE org_grn = OLD.grn ORDER BY grn COLLATE "C" FOR UPDATE;
    RETURN OLD;
END;
$function$;

DROP FUNCTION agent_execution_admit(text,bytea,text,timestamp with time zone,timestamp with time zone);
CREATE OR REPLACE FUNCTION bot_execution_admit(p_bot_grn text, p_token_hash bytea, p_serial text, p_not_before timestamp with time zone, p_not_after timestamp with time zone)
 RETURNS text
 LANGUAGE plpgsql
AS $function$
DECLARE
    v_token_hash bytea;
BEGIN
    SELECT token_hash INTO v_token_hash
    FROM bot_executions WHERE bot_grn = p_bot_grn
    FOR SHARE;
    IF NOT FOUND THEN
        RETURN 'unknown_bot';
    END IF;
    IF p_token_hash IS NULL THEN
        RETURN 'token_required';
    ELSIF v_token_hash IS NULL OR v_token_hash <> p_token_hash THEN
        RETURN 'token_stale';
    END IF;
    IF NOT bot_credential_current(p_bot_grn, p_serial, p_not_before, p_not_after) THEN
        RETURN 'credential_fenced';
    END IF;
    RETURN 'admitted';
END
$function$;

DROP FUNCTION agent_credential_current(text,text,timestamp with time zone,timestamp with time zone);
CREATE OR REPLACE FUNCTION bot_credential_current(p_bot_grn text, p_serial text, p_not_before timestamp with time zone, p_not_after timestamp with time zone)
 RETURNS boolean
 LANGUAGE sql
 STABLE
AS $function$
    SELECT p_not_before <= clock_timestamp()
       AND clock_timestamp() < p_not_after
       AND EXISTS (
           SELECT 1 FROM bot_executions e
           JOIN bot_access_tokens t ON t.bot_grn = e.bot_grn
           JOIN bot_assignments a
             ON a.bot_grn = t.bot_grn
            AND a.assignee_grn = t.assignee_grn
            AND a.epoch = t.epoch
           WHERE e.bot_grn = p_bot_grn
             AND t.serial = p_serial
             AND t.lineage IS NOT DISTINCT FROM e.lineage
             AND t.expires_at > clock_timestamp())
$function$;

CREATE OR REPLACE FUNCTION policy_outbox_track()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    v_row jsonb;
    v_member text;
    v_old jsonb;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
    v_old := CASE TG_OP WHEN 'INSERT' THEN NULL ELSE to_jsonb(OLD) END;
    CASE TG_TABLE_NAME
        WHEN 'orgs' THEN
            PERFORM policy_outbox_mark('Iam::Org', v_row->>'grn');
            PERFORM policy_outbox_mark('Iam::OrgMembers', v_row->>'grn');
        WHEN 'groups' THEN
            IF TG_OP <> 'UPDATE' THEN
                PERFORM policy_outbox_mark('Iam::Team', v_row->>'grn');
            END IF;
            IF TG_OP <> 'UPDATE'
               OR (v_old->'roles') IS DISTINCT FROM (v_row->'roles') THEN
                PERFORM policy_outbox_mark('Iam::ScopedRoleLink', v_row->>'grn');
            END IF;
        WHEN 'projects' THEN
            IF TG_OP <> 'UPDATE' THEN
                PERFORM policy_outbox_mark('Iam::Project', v_row->>'grn');
            END IF;
            IF TG_OP <> 'UPDATE'
               OR (v_old->'roles') IS DISTINCT FROM (v_row->'roles') THEN
                PERFORM policy_outbox_mark('Iam::ScopedRoleLink', v_row->>'grn');
            END IF;
        WHEN 'users' THEN
            PERFORM policy_outbox_mark('Iam::User', v_row->>'grn');
        WHEN 'bots' THEN
            PERFORM policy_outbox_mark('Iam::Bot', v_row->>'grn');
        WHEN 'operators' THEN
            PERFORM policy_outbox_mark('Iam::Operator', v_row->>'grn');
        WHEN 'operator_delegations' THEN
            PERFORM policy_outbox_mark('Iam::Operator', v_row->>'operator_grn');
        WHEN 'installations' THEN
            PERFORM policy_outbox_mark('Iam::Installation', v_row->>'grn');
        WHEN 'instances' THEN
            PERFORM policy_outbox_mark('Iam::Instance', v_row->>'grn');
        WHEN 'bot_supervisors' THEN
            PERFORM policy_outbox_mark('Iam::Supervisor', v_row->>'grn');
        WHEN 'bot_assignments' THEN
            -- A bot moving from one assignee to another changes
            -- what each supervisor holds, so both are marked.
            IF grn_type(v_old->>'assignee_grn') = 'supervisor' THEN
                PERFORM policy_outbox_mark('Iam::Supervisor', v_old->>'assignee_grn');
            END IF;
            IF grn_type(v_row->>'assignee_grn') = 'supervisor' THEN
                PERFORM policy_outbox_mark('Iam::Supervisor', v_row->>'assignee_grn');
            END IF;
        WHEN 'org_members' THEN
            PERFORM policy_outbox_mark('Iam::RoleLink',
                (v_row->>'org_grn') || ' ' || (v_row->>'user_grn'));
            IF TG_OP <> 'UPDATE' THEN
                PERFORM policy_outbox_mark('Iam::User', v_row->>'user_grn');
            END IF;
        WHEN 'message_consents' THEN
            IF ((v_old->>'a_consented_at') IS NOT NULL)
               <> (TG_OP <> 'DELETE' AND (v_row->>'a_consented_at') IS NOT NULL) THEN
                PERFORM policy_outbox_mark('Iam::Org', v_row->>'org_a');
            END IF;
            IF ((v_old->>'b_consented_at') IS NOT NULL)
               <> (TG_OP <> 'DELETE' AND (v_row->>'b_consented_at') IS NOT NULL) THEN
                PERFORM policy_outbox_mark('Iam::Org', v_row->>'org_b');
            END IF;
        WHEN 'group_members', 'project_members' THEN
            v_member := v_row->>'member_grn';
            IF grn_service(v_member) = 'iam' THEN
                CASE grn_type(v_member)
                    WHEN 'user' THEN PERFORM policy_outbox_mark('Iam::User', v_member);
                    WHEN 'bot' THEN PERFORM policy_outbox_mark('Iam::Bot', v_member);
                    ELSE NULL;
                END CASE;
            END IF;
    END CASE;
    RETURN NULL;
END
$function$;

CREATE OR REPLACE FUNCTION bot_identifier_free(p_org text, p_id text)
 RETURNS void
 LANGUAGE plpgsql
AS $function$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended('bot ' || p_org || '/' || p_id, 0));
    IF EXISTS (SELECT 1 FROM bots WHERE grn_org(grn) = p_org AND grn_id(grn) = p_id)
       AND EXISTS (SELECT 1 FROM bot_declarations
                   WHERE grn_org(instance_grn) = p_org AND id = p_id) THEN
        RAISE EXCEPTION 'bot % of % is held by a bot record and a declaration', p_id, p_org
            USING ERRCODE = 'unique_violation';
    END IF;
END
$function$;

CREATE OR REPLACE FUNCTION bot_identifier_held()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
BEGIN
    IF TG_TABLE_NAME = 'bots' THEN
        PERFORM bot_identifier_free(grn_org(NEW.grn), grn_id(NEW.grn));
    ELSE
        PERFORM bot_identifier_free(grn_org(NEW.instance_grn), NEW.id);
    END IF;
    RETURN NULL;
END
$function$;

DROP FUNCTION agents_state_since();
CREATE OR REPLACE FUNCTION bots_state_since()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
DECLARE
    changed boolean := false;
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.provisioning_since := NEW.created_at;
        NEW.runtime_since := NEW.created_at;
        RETURN NEW;
    END IF;
    IF NEW.provisioning_state IS DISTINCT FROM OLD.provisioning_state THEN
        NEW.provisioning_since := now();
        INSERT INTO bot_events (bot_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.provisioning_since, 'provisioning', NEW.provisioning_state, OLD.provisioning_state);
        changed := true;
    ELSE
        NEW.provisioning_since := OLD.provisioning_since;
    END IF;
    IF NEW.runtime_state IS DISTINCT FROM OLD.runtime_state THEN
        NEW.runtime_since := now();
        INSERT INTO bot_events (bot_grn, at, kind, state, previous)
        VALUES (NEW.grn, NEW.runtime_since, 'runtime', NEW.runtime_state, OLD.runtime_state);
        changed := true;
    ELSE
        NEW.runtime_since := OLD.runtime_since;
    END IF;
    IF changed THEN
        DELETE FROM bot_events
        WHERE bot_grn = NEW.grn
          AND id NOT IN (
              SELECT id FROM bot_events WHERE bot_grn = NEW.grn
              ORDER BY at DESC, id DESC LIMIT 100);
    END IF;
    RETURN NEW;
END;
$function$;

DROP FUNCTION policy_entity_state(text,text);
CREATE OR REPLACE FUNCTION policy_entity_state(p_type text, p_id text)
 RETURNS TABLE(org text, members text, parent_types text[], parent_ids text[], operations text[], bot text)
 LANGUAGE sql
 STABLE
AS $function$
    WITH self AS (
        SELECT grn AS org, grn AS members FROM orgs
            WHERE p_type = 'Iam::Org' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM orgs
            WHERE p_type = 'Iam::OrgMembers' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM groups
            WHERE p_type = 'Iam::Team' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM projects
            WHERE p_type = 'Iam::Project' AND grn = p_id
        UNION ALL
        SELECT NULL, NULL FROM users
            WHERE p_type = 'Iam::User' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM operators
            WHERE p_type = 'Iam::Operator' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM installations
            WHERE p_type = 'Iam::Installation' AND grn = p_id
        UNION ALL
        SELECT org_grn, NULL FROM instances
            WHERE p_type = 'Iam::Instance' AND grn = p_id
        UNION ALL
        SELECT g.org_grn, NULL FROM bot_supervisors v
            JOIN bots g ON g.grn = v.bot_grn
            WHERE p_type = 'Iam::Supervisor' AND v.grn = p_id
              AND v.ended_at IS NULL
        UNION ALL
        SELECT i.org_grn, NULL FROM bot_declarations d
            JOIN instances i ON i.grn = d.instance_grn
            WHERE p_type = 'Iam::Bot' AND d.id = split_part(p_id, '/', 4)
              AND p_id = 'grn:' || grn_id(i.org_grn) || '/iam/bot/' || d.id
              AND d.kind = 'Bot' AND NOT d.tombstoned
        UNION ALL
        SELECT org_grn, NULL FROM registered_bots
            WHERE p_type = 'Iam::Bot' AND grn = p_id AND state = 'active'
    ), held (op) AS (
        SELECT o FROM operator_delegations d, unnest(d.operations) AS o
        WHERE p_type = 'Iam::Operator' AND d.operator_grn = p_id
          AND d.ended_at IS NULL
        UNION ALL
        SELECT f FROM installations n
            JOIN apps a ON a.grn = n.app_grn, unnest(a.fixed_policies) AS f
        WHERE p_type = 'Iam::Installation' AND n.grn = p_id
          AND n.revoked_at IS NULL
    ), holding (bot) AS (
        SELECT v.bot_grn FROM bot_supervisors v
            JOIN bot_assignments a
              ON a.bot_grn = v.bot_grn AND a.assignee_grn = v.grn
        WHERE p_type = 'Iam::Supervisor' AND v.grn = p_id
          AND v.ended_at IS NULL
    ), parents (ptype, pid) AS (
        SELECT 'Iam::Org', s.org FROM self s
            WHERE p_type IN ('Iam::Team', 'Iam::Project', 'Iam::Bot', 'Iam::Operator',
                             'Iam::Supervisor', 'Iam::Installation', 'Iam::Bot')
        UNION ALL
        SELECT 'Iam::OrgMembers', s.org FROM self s
            WHERE p_type IN ('Iam::Bot', 'Iam::Operator', 'Iam::Supervisor',
                             'Iam::Installation', 'Iam::Bot')
        UNION ALL
        SELECT 'Iam::Installation', i.installation_grn FROM instances i
            WHERE p_type = 'Iam::Instance' AND i.grn = p_id
        UNION ALL
        SELECT 'Iam::OrgMembers', m.org_grn FROM org_members m
            WHERE p_type = 'Iam::User' AND m.user_grn = p_id
        UNION ALL
        SELECT 'Iam::Team', m.group_grn FROM group_members m
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
        UNION ALL
        SELECT 'Iam::Project', m.project_grn FROM project_members m
            WHERE p_type IN ('Iam::User', 'Iam::Bot') AND m.member_grn = p_id
    )
    SELECT s.org, s.members,
           COALESCE(array_agg(p.ptype ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           COALESCE(array_agg(p.pid ORDER BY p.ptype, p.pid)
                    FILTER (WHERE p.ptype IS NOT NULL), '{}'::text[]),
           ARRAY(SELECT h.op FROM held h ORDER BY h.op COLLATE "C"),
           (SELECT w.bot FROM holding w)
    FROM self s LEFT JOIN parents p ON true
    GROUP BY s.org, s.members
$function$;

-- The triggers dropped above, over the renamed function.
CREATE TRIGGER operators_hold_bot_access_tokens BEFORE DELETE ON operators FOR EACH ROW EXECUTE FUNCTION operators_hold_bot_access_tokens();
CREATE TRIGGER bots_state_since BEFORE INSERT OR UPDATE ON bots FOR EACH ROW EXECUTE FUNCTION bots_state_since();

-- Stored names of the credential an event concerns and of the path a
-- machine authentication took.
ALTER TABLE audit_credential_events DROP CONSTRAINT audit_credential_events_credential;
UPDATE audit_credential_events SET credential = 'bot_access_token' WHERE credential = 'agent_token';
ALTER TABLE audit_credential_events ADD CONSTRAINT audit_credential_events_credential
    CHECK (credential IN ('operator_certificate', 'supervisor_certificate', 'supervisor_credential',
                          'bot_access_token', 'instance_registration_token'));
ALTER TABLE machine_authentication_evidence DROP CONSTRAINT machine_authentication_evidence_path;
UPDATE machine_authentication_evidence SET path = 'bot_mint' WHERE path = 'agent_mint';
ALTER TABLE machine_authentication_evidence ADD CONSTRAINT machine_authentication_evidence_path
    CHECK (path IN ('certificate', 'token', 'exchange_shared_secret', 'exchange_private_key_jwt',
                    'bot_mint', 'audience_token'));

