-- The four tables have been kept complete, so dropping org_changes
-- loses the rows of the kinds they lack and nothing else. The
-- functions of ADR-0201 write audit_change_events again.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION audit_org_created() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO audit_change_events (org_grn, subject_grn, change)
    VALUES (NEW.grn, NEW.grn, 'org_created');
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION audit_member_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO audit_change_events (org_grn, subject_grn, change, role_after)
        VALUES (NEW.org_grn, NEW.user_grn, 'member_added', NEW.role);
    ELSIF TG_OP = 'UPDATE' THEN
        IF NEW.role IS DISTINCT FROM OLD.role THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after)
            VALUES (NEW.org_grn, NEW.user_grn, 'member_role_changed', OLD.role, NEW.role);
        END IF;
        IF NEW.suspended_at IS NOT NULL
            AND (OLD.suspended_at IS NULL OR OLD.suspended_by_deletion AND NOT NEW.suspended_by_deletion) THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after)
            VALUES (NEW.org_grn, NEW.user_grn, 'member_suspended', NEW.role, NEW.role);
        ELSIF OLD.suspended_at IS NOT NULL AND NEW.suspended_at IS NULL THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after)
            VALUES (NEW.org_grn, NEW.user_grn, 'member_resumed', NEW.role, NEW.role);
        END IF;
    ELSE
        -- A membership that goes because its organization does has
        -- no organization left to reference.
        INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before)
        SELECT OLD.org_grn, OLD.user_grn, 'member_removed', OLD.role
        WHERE EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn);
    END IF;
    RETURN NULL;
END
$$;

DROP TRIGGER org_change_carried ON audit_change_events;
DROP TRIGGER org_change_carried ON audit_connection_events;
DROP TRIGGER org_change_carried ON audit_skill_events;
DROP TRIGGER org_change_carried ON audit_bot_reach_changes;
ALTER TABLE audit_change_events DROP COLUMN org_change_id;
ALTER TABLE audit_connection_events DROP COLUMN org_change_id;
ALTER TABLE audit_skill_events DROP COLUMN org_change_id;
ALTER TABLE audit_bot_reach_changes DROP COLUMN org_change_id;

DROP TABLE org_changes;
-- Their triggers go with them.
DROP FUNCTION org_change_of_row() CASCADE;
DROP FUNCTION org_change_invitation_expired() CASCADE;
DROP FUNCTION org_change_values(jsonb);
DROP FUNCTION org_change_from_member_event();
DROP FUNCTION org_change_from_connection_event();
DROP FUNCTION org_change_from_skill_event();
DROP FUNCTION org_change_from_bot_reach();
DROP FUNCTION org_change_written();
DROP FUNCTION org_change_setting();
