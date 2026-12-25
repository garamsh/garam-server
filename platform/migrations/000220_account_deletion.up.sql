-- An account whose deletion was asked for, and when erasing it began
-- (garam ADR-0420). The date it is erased on is kept, so the person's
-- stands whatever the wait is changed to.
--
-- What this does to stored rows: org_members gains a column that is false
-- in each.
SET LOCAL lock_timeout = '5s';

ALTER TABLE users
    ADD COLUMN deletion_requested_at timestamptz,
    ADD COLUMN deletion_due_at timestamptz,
    ADD COLUMN deletion_started_at timestamptz,
    ADD CONSTRAINT users_deletion_has_a_date
        CHECK ((deletion_requested_at IS NULL) = (deletion_due_at IS NULL)),
    ADD CONSTRAINT users_deletion_is_asked_first
        CHECK (deletion_started_at IS NULL OR deletion_requested_at IS NOT NULL);
CREATE INDEX users_deletion_idx ON users (deletion_due_at) WHERE deletion_due_at IS NOT NULL;

-- A suspension the request made, and no administrator since: taking the
-- request back ends these alone.
ALTER TABLE org_members
    ADD COLUMN suspended_by_deletion boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT org_members_deletion_suspends
        CHECK (suspended_at IS NOT NULL OR NOT suspended_by_deletion);

-- An administrator who suspends a member the request had suspended is
-- recorded as one who suspends an active member is.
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

ALTER TABLE audit_account_events
    DROP CONSTRAINT audit_account_events_change_check,
    ADD CONSTRAINT audit_account_events_change_check
        CHECK (change IN ('password_changed', 'password_reset', 'deletion_requested', 'deletion_cancelled'));
