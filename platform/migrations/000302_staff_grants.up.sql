-- What an owner allows garam's staff to read, and what they read
-- (ADR-0479 decisions 10 to 12).
--
-- What this adds:
--   staff_grants: one row for each time an owner allows it. It has its
--       end from the start and is only ended, sooner. The reason is
--       sealed under the organization's space key.
--   staff_grant_scopes: what a grant opens, written with it and never
--       after: of a team or a project its documents or its bots, and a
--       task by itself.
--   staff_reads: a line for each answer garam's staff were given. Nobody
--       changes or deletes one, but with its organization.
--   inbox_rows.company: three things done with the access of garam's
--       staff.
--
-- What this does to stored rows: nothing. The tables are new, and no row
-- of inbox_rows says anything that it may no longer say: migration
-- 000303 reads them.
-- The tables it changes are locked first, in the order the server's own
-- writes take them. A lock that is not had in 5 seconds is given up, so
-- that nobody queues behind the wait, and asked for again, 12 times in
-- all.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs, org_members IN SHARE ROW EXCLUSIVE MODE;
            LOCK TABLE inbox_rows IN ACCESS EXCLUSIVE MODE;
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

CREATE TABLE staff_grants (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- Owners when they did it. They name no foreign key, since the row
    -- outlives an account.
    allowed_by  text NOT NULL,
    ended_by    text,
    started_at  timestamptz NOT NULL,
    ends_at     timestamptz NOT NULL,
    -- When it ended before ends_at, and by nobody where garam ended it.
    ended_at    timestamptz,
    reason      bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    -- The transaction that made it, which alone writes what it opens.
    made_in     xid8 NOT NULL,
    UNIQUE (id, org_grn),
    CONSTRAINT staff_grants_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT staff_grants_sealed_check CHECK (
        octet_length(reason) >= 33 AND substring(reason FOR 5) = '\x01'::bytea || int4send(key_version)),
    CONSTRAINT staff_grants_ends_check CHECK (
        ends_at IN (started_at + interval '24 hours', started_at + interval '72 hours', started_at + interval '168 hours')),
    CONSTRAINT staff_grants_ended_check CHECK (ended_at <= ends_at AND (ended_by IS NULL OR ended_at IS NOT NULL))
);
CREATE INDEX staff_grants_of_org ON staff_grants (org_grn, started_at DESC, id DESC);

CREATE TABLE staff_grant_scopes (
    grant_id  uuid NOT NULL REFERENCES staff_grants (id) ON DELETE CASCADE,
    thing_grn text NOT NULL,
    opens     text NOT NULL CHECK (opens IN ('documents', 'bots', 'task')),
    PRIMARY KEY (grant_id, thing_grn, opens)
);

CREATE TABLE staff_reads (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    grant_id   uuid NOT NULL,
    -- The member of garam's staff, and the name they went by then. They
    -- name no foreign key, since the line outlives their account.
    staff_grn  text NOT NULL,
    staff_name text NOT NULL CHECK (staff_name <> ''),
    -- What was answered, and what kind of thing it was. Of a list, item
    -- is what it was of and listed how many it named.
    item_grn   text NOT NULL CHECK (item_grn <> ''),
    kind       text NOT NULL CHECK (kind <> ''),
    listed     integer CHECK (listed >= 0),
    at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- A line is of a grant of the same organization.
    CONSTRAINT staff_reads_grant_fkey FOREIGN KEY (grant_id, org_grn) REFERENCES staff_grants (id, org_grn) ON DELETE CASCADE
);
CREATE INDEX staff_reads_of_org ON staff_reads (org_grn, at DESC, id DESC);
CREATE INDEX staff_reads_of_grant ON staff_reads (grant_id, org_grn);

-- A grant begins now, whatever its writer says, and lasts as long as
-- they say.
CREATE FUNCTION staff_grants_begin() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    v_lasts interval := make_interval(secs => extract(epoch FROM NEW.ends_at - NEW.started_at)::float8);
BEGIN
    NEW.started_at := clock_timestamp();
    NEW.ends_at := NEW.started_at + v_lasts;
    NEW.made_in := pg_current_xact_id();
    RETURN NEW;
END
$$;
CREATE TRIGGER staff_grants_begin BEFORE INSERT ON staff_grants
    FOR EACH ROW EXECUTE FUNCTION staff_grants_begin();

-- A grant is ended, once, and its reason may be sealed anew under a
-- later key. Nothing else of it changes, so no end is put off.
CREATE FUNCTION staff_grants_only_end() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF (NEW.id, NEW.org_grn, NEW.allowed_by, NEW.started_at, NEW.ends_at, NEW.made_in)
        IS DISTINCT FROM (OLD.id, OLD.org_grn, OLD.allowed_by, OLD.started_at, OLD.ends_at, OLD.made_in)
        OR OLD.ended_at IS NOT NULL AND (NEW.ended_at, NEW.ended_by) IS DISTINCT FROM (OLD.ended_at, OLD.ended_by) THEN
        RAISE EXCEPTION 'staff_grants: a grant is only ended, and once';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER staff_grants_only_end BEFORE UPDATE ON staff_grants
    FOR EACH ROW EXECUTE FUNCTION staff_grants_only_end();

-- What a grant opens is written in the transaction that makes it.
CREATE FUNCTION staff_grant_scopes_with_grant() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM staff_grants g WHERE g.id = NEW.grant_id AND g.made_in = pg_current_xact_id()) THEN
        RAISE EXCEPTION 'staff_grant_scopes: a grant that is made opens nothing more';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER staff_grant_scopes_with_grant BEFORE INSERT ON staff_grant_scopes
    FOR EACH ROW EXECUTE FUNCTION staff_grant_scopes_with_grant();

-- These rows go with their organization alone, whose own row is gone by
-- the time theirs are deleted.
CREATE FUNCTION staff_rows_stay() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'DELETE' AND NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '%: a row is not changed or deleted', TG_TABLE_NAME;
END
$$;
CREATE TRIGGER staff_grants_stay BEFORE DELETE ON staff_grants
    FOR EACH ROW EXECUTE FUNCTION staff_rows_stay();
CREATE TRIGGER staff_reads_stay BEFORE UPDATE OR DELETE ON staff_reads
    FOR EACH ROW EXECUTE FUNCTION staff_rows_stay();
CREATE FUNCTION staff_grant_scopes_stay() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'DELETE' AND NOT EXISTS (SELECT 1 FROM staff_grants WHERE id = OLD.grant_id) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'staff_grant_scopes: a row is not changed or deleted';
END
$$;
CREATE TRIGGER staff_grant_scopes_stay BEFORE UPDATE OR DELETE ON staff_grant_scopes
    FOR EACH ROW EXECUTE FUNCTION staff_grant_scopes_stay();

-- Nor are they emptied at once.
CREATE FUNCTION staff_rows_not_emptied() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '%: a row is not changed or deleted', TG_TABLE_NAME;
END
$$;
CREATE TRIGGER staff_grants_not_emptied BEFORE TRUNCATE ON staff_grants
    FOR EACH STATEMENT EXECUTE FUNCTION staff_rows_not_emptied();
CREATE TRIGGER staff_grant_scopes_not_emptied BEFORE TRUNCATE ON staff_grant_scopes
    FOR EACH STATEMENT EXECUTE FUNCTION staff_rows_not_emptied();
CREATE TRIGGER staff_reads_not_emptied BEFORE TRUNCATE ON staff_reads
    FOR EACH STATEMENT EXECUTE FUNCTION staff_rows_not_emptied();

-- No grant begins in an organization that is being deleted.
CREATE TRIGGER staff_grants_not_while_deleted BEFORE INSERT ON staff_grants
    FOR EACH ROW EXECUTE FUNCTION refuse_joining_a_deleted_org();

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE ON staff_grants
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');

ALTER TABLE inbox_rows DROP CONSTRAINT inbox_rows_company_check;
ALTER TABLE inbox_rows ADD CONSTRAINT inbox_rows_company_check CHECK (company IN (
    'export_asked', 'export_downloaded', 'export_failed', 'staff_allowed', 'staff_changed', 'staff_ended')) NOT VALID;

-- A grant ends at once where who allowed it is no owner any more or is
-- suspended, whichever way that came about. garam ends it, which a line
-- of org_changes says, and whoever runs the organization is told.
CREATE FUNCTION staff_grant_owner_left() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) OR EXISTS (
        SELECT 1 FROM org_members m
        WHERE m.org_grn = OLD.org_grn AND m.user_grn = OLD.user_grn AND m.role = 'owner' AND m.suspended_at IS NULL) THEN
        RETURN NULL;
    END IF;
    WITH ended AS (
        UPDATE staff_grants g SET ended_at = least(clock_timestamp(), g.ends_at)
        WHERE g.org_grn = OLD.org_grn AND g.allowed_by = OLD.user_grn AND g.ended_at IS NULL AND g.ends_at > clock_timestamp()
        RETURNING g.id
    ), said AS (
        INSERT INTO org_changes (org_grn, event, kind, item, actor_kind)
        SELECT OLD.org_grn, 'staff_access_ended', 'organization', ended.id::text, 'garam' FROM ended
    )
    INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id, company)
    SELECT m.user_grn, m.org_grn, 'company', 'grn:' || grn_id(m.org_grn) || '/iam/staff-grant/' || ended.id,
        'company', ended.id, 'staff_ended'
    FROM ended, org_members m
    WHERE m.org_grn = OLD.org_grn AND m.role IN ('owner', 'admin') AND m.suspended_at IS NULL;
    RETURN NULL;
END
$$;
CREATE TRIGGER staff_grant_owner_left AFTER UPDATE OR DELETE ON org_members
    FOR EACH ROW WHEN (OLD.role = 'owner') EXECUTE FUNCTION staff_grant_owner_left();
