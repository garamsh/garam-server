-- A deletion asked for is forgotten, and the memberships it suspended
-- stay suspended until an administrator resumes them.
SET LOCAL lock_timeout = '5s';
-- What was recorded stays recorded, so the check holds new rows alone.
ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check CHECK (change IN ('password_changed', 'password_reset')) NOT VALID;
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
        IF OLD.suspended_at IS NULL AND NEW.suspended_at IS NOT NULL THEN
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
ALTER TABLE org_members
    DROP CONSTRAINT org_members_deletion_suspends,
    DROP COLUMN suspended_by_deletion;
ALTER TABLE users
    DROP CONSTRAINT users_deletion_is_asked_first,
    DROP CONSTRAINT users_deletion_has_a_date,
    DROP COLUMN deletion_due_at,
    DROP COLUMN deletion_requested_at,
    DROP COLUMN deletion_started_at;
