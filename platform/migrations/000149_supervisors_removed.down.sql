-- The tables come back empty: the approvals, supervisors, credentials
-- and tokens the up migration dropped are not restored, and the feed is
-- not told of a supervisor again.

CREATE TABLE bot_enrollments (
    id uuid NOT NULL,
    org_grn text NOT NULL,
    bot_grn text NOT NULL,
    supervisor_grn text NOT NULL,
    host_name text NOT NULL,
    expected_assignee_grn text,
    expected_epoch integer,
    request_id text NOT NULL,
    approved_by text NOT NULL,
    secret_sha256 bytea NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    withdrawn_at timestamp with time zone,
    consumed_at timestamp with time zone,
    request_sha256 bytea,
    epoch integer,
    lineage uuid,
    placement text DEFAULT 'standalone'::text NOT NULL,
    replaced_activation_id uuid,
    CONSTRAINT bot_enrollments_consumption_is_whole CHECK ((((consumed_at IS NULL) = (request_sha256 IS NULL)) AND ((consumed_at IS NULL) = (epoch IS NULL)) AND ((consumed_at IS NULL) = (lineage IS NULL)))),
    CONSTRAINT bot_enrollments_epoch_check CHECK ((epoch > 0)),
    CONSTRAINT bot_enrollments_expected_epoch_check CHECK ((expected_epoch > 0)),
    CONSTRAINT bot_enrollments_host_name_check CHECK (((char_length(host_name) >= 1) AND (char_length(host_name) <= 100))),
    CONSTRAINT bot_enrollments_placement_check CHECK ((placement = ANY (ARRAY['standalone'::text, 'direct'::text]))),
    CONSTRAINT bot_enrollments_replaced_activation_is_spent CHECK (((replaced_activation_id IS NULL) OR ((consumed_at IS NOT NULL) AND (expected_assignee_grn IS NOT NULL)))),
    CONSTRAINT bot_enrollments_replacement_is_whole CHECK (((expected_assignee_grn IS NULL) = (expected_epoch IS NULL))),
    CONSTRAINT bot_enrollments_request_id_check CHECK ((request_id ~ '^[A-Za-z0-9._~-]{1,128}$'::text)),
    CONSTRAINT bot_enrollments_request_sha256_check CHECK ((octet_length(request_sha256) = 32)),
    CONSTRAINT bot_enrollments_secret_sha256_check CHECK ((octet_length(secret_sha256) = 32)),
    CONSTRAINT bot_enrollments_spent_once CHECK (((withdrawn_at IS NULL) OR (consumed_at IS NULL)))
);

CREATE TABLE bot_supervisors (
    grn text NOT NULL,
    bot_grn text NOT NULL,
    enrollment_id uuid NOT NULL,
    host_name text NOT NULL,
    registered_at timestamp with time zone NOT NULL,
    ended_at timestamp with time zone,
    isolation text DEFAULT 'unknown'::text NOT NULL,
    CONSTRAINT bot_supervisors_host_name_check CHECK (((char_length(host_name) >= 1) AND (char_length(host_name) <= 100))),
    CONSTRAINT bot_supervisors_isolation_check CHECK ((isolation = ANY (ARRAY['isolated'::text, 'on_this_pc'::text, 'unknown'::text])))
);

CREATE TABLE supervisor_credentials (
    id bigint NOT NULL,
    supervisor_grn text NOT NULL,
    credential_hash text NOT NULL,
    issued_at timestamp with time zone NOT NULL
);

ALTER TABLE supervisor_credentials ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME supervisor_credentials_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE supervisor_tokens (
    token_hash text NOT NULL,
    credential_id bigint NOT NULL,
    issued_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL
);

ALTER TABLE bot_enrollments
    ADD CONSTRAINT bot_enrollments_ownership CHECK (((grn_service(bot_grn) = 'iam'::text) AND (grn_type(bot_grn) = 'bot'::text) AND (grn_service(supervisor_grn) = 'iam'::text) AND (grn_type(supervisor_grn) = 'supervisor'::text) AND (grn_org(bot_grn) = grn_id(org_grn)) AND (grn_org(supervisor_grn) = grn_id(org_grn)) AND (grn_org(bot_grn) <> ''::text))) NOT VALID;

ALTER TABLE ONLY bot_enrollments
    ADD CONSTRAINT bot_enrollments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY bot_enrollments
    ADD CONSTRAINT bot_enrollments_request UNIQUE (org_grn, request_id);

ALTER TABLE ONLY bot_enrollments
    ADD CONSTRAINT bot_enrollments_secret_sha256_key UNIQUE (secret_sha256);

ALTER TABLE ONLY bot_enrollments
    ADD CONSTRAINT bot_enrollments_supervisor_grn_key UNIQUE (supervisor_grn);

ALTER TABLE ONLY bot_supervisors
    ADD CONSTRAINT bot_supervisors_enrollment_id_key UNIQUE (enrollment_id);

ALTER TABLE bot_supervisors
    ADD CONSTRAINT bot_supervisors_ownership CHECK (((grn_service(grn) = 'iam'::text) AND (grn_type(grn) = 'supervisor'::text) AND (grn_org(grn) = grn_org(bot_grn)) AND (grn_org(grn) <> ''::text))) NOT VALID;

ALTER TABLE ONLY bot_supervisors
    ADD CONSTRAINT bot_supervisors_pkey PRIMARY KEY (grn);

ALTER TABLE ONLY supervisor_credentials
    ADD CONSTRAINT supervisor_credentials_hash_unique UNIQUE (credential_hash);

ALTER TABLE ONLY supervisor_credentials
    ADD CONSTRAINT supervisor_credentials_pkey PRIMARY KEY (id);

ALTER TABLE ONLY supervisor_credentials
    ADD CONSTRAINT supervisor_credentials_supervisor_unique UNIQUE (supervisor_grn);

ALTER TABLE ONLY supervisor_tokens
    ADD CONSTRAINT supervisor_tokens_pkey PRIMARY KEY (token_hash);

CREATE INDEX bot_enrollments_bot_idx ON bot_enrollments USING btree (bot_grn);

CREATE UNIQUE INDEX bot_supervisors_current_idx ON bot_supervisors USING btree (bot_grn) WHERE (ended_at IS NULL);

CREATE INDEX supervisor_tokens_credential_id_issued_at_idx ON supervisor_tokens USING btree (credential_id, issued_at);

ALTER TABLE ONLY bot_enrollments
    ADD CONSTRAINT bot_enrollments_org_grn_fkey FOREIGN KEY (org_grn) REFERENCES orgs(grn) ON DELETE CASCADE;

ALTER TABLE ONLY bot_supervisors
    ADD CONSTRAINT bot_supervisors_bot_grn_fkey FOREIGN KEY (bot_grn) REFERENCES bot_executions(bot_grn) ON DELETE CASCADE;

ALTER TABLE ONLY bot_supervisors
    ADD CONSTRAINT bot_supervisors_enrollment_id_fkey FOREIGN KEY (enrollment_id) REFERENCES bot_enrollments(id) ON DELETE CASCADE;

ALTER TABLE ONLY supervisor_credentials
    ADD CONSTRAINT supervisor_credentials_supervisor_grn_fkey FOREIGN KEY (supervisor_grn) REFERENCES bot_supervisors(grn) ON DELETE CASCADE;

ALTER TABLE ONLY supervisor_tokens
    ADD CONSTRAINT supervisor_tokens_credential_id_fkey FOREIGN KEY (credential_id) REFERENCES supervisor_credentials(id) ON DELETE CASCADE;

CREATE TRIGGER policy_outbox_bot_supervisors AFTER INSERT OR DELETE OR UPDATE OF ended_at, bot_grn ON bot_supervisors FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();
CREATE TRIGGER policy_outbox_bot_assignments AFTER INSERT OR DELETE OR UPDATE OF assignee_grn ON bot_assignments FOR EACH ROW EXECUTE FUNCTION policy_outbox_track();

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
