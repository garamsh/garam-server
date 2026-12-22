-- An operator's identifier is used once.
--
-- operator_identifiers holds every identifier an organization has
-- registered an operator under. A registration takes the identifier as
-- its row is written, and nothing gives one back: not the operator's
-- deletion and not its organization's, so the table references neither
-- (ADR-0398).
--
-- What this does to stored rows: operator_identifiers is filled from the
-- operators there are and from the operator GRNs the database holds. An
-- identifier it holds nowhere cannot be found and is not taken. No row
-- makes this fail.
--
-- operators takes no write until this commits. A lock that is not had
-- in 5 seconds is given up, so that nobody queues behind the wait, and
-- asked for again, 12 times in all. A run that ends without it, or
-- without a later lock, is undone whole.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE operators IN SHARE ROW EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

CREATE TABLE operator_identifiers (
    grn      text PRIMARY KEY,
    taken_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO operator_identifiers (grn) SELECT grn FROM operators;

DO $$
DECLARE
    v_source text[];
BEGIN
    FOREACH v_source SLICE 1 IN ARRAY ARRAY[
        ['operators', 'manager_grn'],
        ['operator_assertions', 'operator_grn'],
        ['policy_outbox', 'entity_id'],
        ['messages', 'recipient_grn'],
        ['messages', 'sender_grn'],
        ['bot_assignments', 'assignee_grn'],
        ['bot_access_tokens', 'assignee_grn'],
        ['bot_access_tokens', 'audience_grn'],
        ['bot_activations', 'audience_grn'],
        ['bot_enrollment_approvals', 'assignee_grn'],
        ['bot_enrollment_approvals', 'expected_assignee_grn'],
        ['bot_enrollment_approvals', 'audience_grn'],
        ['bot_managed_creations', 'controller_grn'],
        ['bot_managed_creations', 'audience_grn'],
        ['operation_authorities', 'actor_grn'],
        ['operation_authorities', 'assignee_grn'],
        ['operation_authorities', 'audience_grn'],
        ['operation_authorities', 'destination_grn'],
        ['operation_authorities', 'target_grn'],
        ['machine_authentication_evidence', 'caller_grn'],
        ['org_messages', 'sender_grn'],
        ['org_messages', 'recipient_grn'],
        ['audit_account_events', 'subject_grn'],
        ['audit_change_events', 'subject_grn'],
        ['audit_credential_events', 'subject_grn'],
        ['audit_credential_events', 'owner_grn'],
        ['audit_send_events', 'sender_grn'],
        ['audit_send_events', 'recipient_grn']
    ] LOOP
        EXECUTE format($q$INSERT INTO operator_identifiers (grn) SELECT DISTINCT %2$I FROM %1$I
            WHERE %2$I LIKE 'grn:%%/iam/operator/%%' ON CONFLICT (grn) DO NOTHING$q$, v_source[1], v_source[2]);
    END LOOP;
END
$$;

CREATE FUNCTION operator_identifier_held() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.grn = OLD.grn THEN
            RETURN NULL;
        END IF;
    END IF;
    INSERT INTO operator_identifiers (grn) VALUES (NEW.grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER operators_operator_identifier
    AFTER INSERT OR UPDATE ON operators
    FOR EACH ROW EXECUTE FUNCTION operator_identifier_held();
