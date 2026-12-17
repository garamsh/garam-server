-- One row per change garam made to who belongs to an organization
-- (ADR-0201): the organization created, a member added or removed, a
-- member's role changed. The rows are written by triggers on the
-- tables that hold the change, so a row commits exactly when its
-- change does, whichever code path made it, and a path added later
-- cannot forget to record.
--
-- Like the send events (ADR-0106) the rows go with their tenant: the
-- organization is referenced and its deletion takes them. A trigger
-- therefore writes nothing for a membership that goes because its
-- organization does, and the organization's deletion leaves no event
-- of its own: there is no tenant left for it to belong to.
--
-- The subject is a user's GRN held as text and not referenced, so a
-- deleted account's rows stay naming it, as a send event names a
-- deleted agent.
CREATE TABLE audit_change_events (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    subject_grn text NOT NULL,
    change      text NOT NULL,
    role_before text,
    role_after  text,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT audit_change_events_change CHECK (
        change IN ('org_created', 'member_added', 'member_removed', 'member_role_changed')
    ),
    CONSTRAINT audit_change_events_roles CHECK (
        (change = 'org_created' AND role_before IS NULL AND role_after IS NULL)
        OR (change = 'member_added' AND role_before IS NULL AND role_after IS NOT NULL)
        OR (change = 'member_removed' AND role_before IS NOT NULL AND role_after IS NULL)
        OR (change = 'member_role_changed' AND role_before IS NOT NULL AND role_after IS NOT NULL)
    )
);

CREATE INDEX audit_change_events_org_idx ON audit_change_events (org_grn, recorded_at DESC, id DESC);

-- The functions keep the search path the migration ran under, so a trigger
-- writes the table of the schema it was created in and not whichever
-- schema a later session names first.
CREATE FUNCTION audit_org_created() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO audit_change_events (org_grn, subject_grn, change)
    VALUES (NEW.grn, NEW.grn, 'org_created');
    RETURN NULL;
END
$$;

CREATE TRIGGER audit_org_created AFTER INSERT ON orgs
    FOR EACH ROW EXECUTE FUNCTION audit_org_created();

CREATE FUNCTION audit_member_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO audit_change_events (org_grn, subject_grn, change, role_after)
        VALUES (NEW.org_grn, NEW.user_grn, 'member_added', NEW.role);
    ELSIF TG_OP = 'UPDATE' THEN
        IF NEW.role IS DISTINCT FROM OLD.role THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after)
            VALUES (NEW.org_grn, NEW.user_grn, 'member_role_changed', OLD.role, NEW.role);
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

CREATE TRIGGER audit_member_changed AFTER INSERT OR UPDATE OR DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION audit_member_changed();
