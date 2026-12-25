-- Deleting an organization as its owner was shown it (ADR-0422).
SET LOCAL lock_timeout = '5s';

-- An order outlives the organization it was placed with: it stays with
-- who placed it, with its conversation and files. deleted_maker is then
-- the identifier the maker had, which may name another organization
-- later, so nothing is decided by it.
ALTER TABLE store_orders
    ALTER COLUMN maker_org_grn DROP NOT NULL,
    ADD COLUMN deleted_maker text,
    ADD CONSTRAINT store_orders_maker CHECK ((maker_org_grn IS NULL) = (deleted_maker IS NOT NULL));

-- Whether an order was placed with maker in its own name or a bot's of
-- it, so that nobody else holds it.
CREATE FUNCTION order_is_makers_own(maker text, for_kind text, for_grn text) RETURNS boolean
    LANGUAGE sql IMMUTABLE AS $$
    SELECT (for_kind = 'organization' AND for_grn = maker)
        OR (for_kind = 'bot' AND grn_org(for_grn) = grn_id(maker))
$$;

CREATE FUNCTION keep_orders_of_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM store_orders o WHERE o.maker_org_grn = OLD.grn AND order_is_makers_own(OLD.grn, o.for_kind, o.for_grn);
    UPDATE store_orders SET maker_org_grn = NULL, deleted_maker = grn_id(OLD.grn) WHERE maker_org_grn = OLD.grn;
    RETURN OLD;
END;
$$;
CREATE TRIGGER orgs_keep_orders BEFORE DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION keep_orders_of_deleted_org();

-- The organizations being deleted. A deletion that did not finish lapses
-- at expires_at and holds nothing back after it.
CREATE TABLE org_deletions (
    org_grn      text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    confirmation text NOT NULL,
    -- Who was a member when it began: nobody else's membership is deleted.
    member_grns  text[] NOT NULL,
    expires_at   timestamptz NOT NULL
);

-- An organization is deleted through org_deletions alone: whoever writes
-- its row has shown the owner what goes and had the clusters and the
-- app connections let go first. It runs before the other BEFORE DELETE
-- triggers of orgs, which PostgreSQL runs by name.
CREATE FUNCTION refuse_deletion_not_begun() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM org_deletions d WHERE d.org_grn = OLD.grn AND d.expires_at > now()) THEN
        RAISE EXCEPTION 'the deletion of the organization was not begun' USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    RETURN OLD;
END;
$$;
CREATE TRIGGER orgs_begun BEFORE DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION refuse_deletion_not_begun();

CREATE FUNCTION refuse_while_org_is_deleted(org text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    -- A deletion holds this row while it begins, so what is written now
    -- is either seen by it or refused here.
    PERFORM 1 FROM orgs WHERE grn = org FOR KEY SHARE;
    IF EXISTS (SELECT 1 FROM org_deletions d WHERE d.org_grn = org AND d.expires_at > now()) THEN
        RAISE EXCEPTION 'the organization is being deleted' USING CONSTRAINT = 'org_deleting';
    END IF;
END;
$$;

CREATE FUNCTION refuse_joining_a_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM refuse_while_org_is_deleted(NEW.org_grn);
    RETURN NEW;
END;
$$;
CREATE TRIGGER org_members_not_while_deleted BEFORE INSERT ON org_members
    FOR EACH ROW EXECUTE FUNCTION refuse_joining_a_deleted_org();

CREATE TRIGGER connections_not_while_deleted BEFORE INSERT ON connections
    FOR EACH ROW EXECUTE FUNCTION refuse_joining_a_deleted_org();

-- Neither the organization installs, nor another one installs its app.
CREATE FUNCTION refuse_installing_of_a_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    owner text;
BEGIN
    SELECT a.org_grn INTO owner FROM apps a WHERE a.grn = NEW.app_grn;
    IF owner IS NOT NULL THEN
        PERFORM refuse_while_org_is_deleted(owner);
    END IF;
    IF NEW.org_grn IS DISTINCT FROM owner THEN
        PERFORM refuse_while_org_is_deleted(NEW.org_grn);
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER installations_not_while_deleted BEFORE INSERT ON installations
    FOR EACH ROW EXECUTE FUNCTION refuse_installing_of_a_deleted_org();

CREATE FUNCTION refuse_declaring_for_a_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM refuse_while_org_is_deleted(i.org_grn) FROM instances i WHERE i.grn = NEW.instance_grn;
    RETURN NEW;
END;
$$;
CREATE TRIGGER bot_declarations_not_while_deleted BEFORE INSERT OR UPDATE ON bot_declarations
    FOR EACH ROW WHEN (NOT NEW.tombstoned) EXECUTE FUNCTION refuse_declaring_for_a_deleted_org();

-- Why an app of another organization is no longer installed, for the
-- organization that had installed it. bots_left is how many bots it ran
-- through the app on its own clusters: garam reaches them no more. One
-- that ends for its owner's deletion reads as app_deleted until the
-- owner is gone.
CREATE TABLE installation_endings (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('app_deleted', 'app_unpublished', 'app_owner_deleted')),
    with_owner boolean NOT NULL DEFAULT false,
    app_name   text NOT NULL,
    owner_grn  text NOT NULL,
    owner_name text NOT NULL,
    bots_left  integer NOT NULL DEFAULT 0 CHECK (bots_left >= 0),
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX installation_endings_org_idx ON installation_endings (org_grn, at DESC);

-- What an instance still runs of what garam declared on it: each live
-- declaration, and each deleted one it has not reported gone since. A
-- report that left its objects out says nothing of them (REP-6). An
-- instance whose connector never made contact runs nothing.
CREATE VIEW running_declarations AS
SELECT d.instance_grn, d.id, d.kind, d.tombstoned, d.updated_at
FROM bot_declarations d
JOIN instance_contacts c ON c.instance_grn = d.instance_grn
LEFT JOIN bot_reports r ON r.instance_grn = d.instance_grn
WHERE NOT d.tombstoned OR r.received_at IS NULL OR r.received_at <= d.updated_at
   OR COALESCE((r.report ->> 'objectsOmitted')::int, 0) > 0
   OR r.report -> 'objects' @> jsonb_build_array(jsonb_build_object('owner', 'garam', 'declarationId', d.id));

-- What leaves with an organization that no foreign key to it takes, and
-- what another organization holds of it, which stays.
CREATE FUNCTION forget_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM messages
    WHERE split_part(recipient_grn, '/', 1) = 'grn:' || grn_id(OLD.grn)
       OR split_part(sender_grn, '/', 1) = 'grn:' || grn_id(OLD.grn);
    DELETE FROM cowork_errand_events WHERE org_grn = OLD.grn;
    DELETE FROM cowork_errands WHERE org_grn = OLD.grn;
    -- A send between two organizations is on record for both. The other
    -- one keeps it; the cascade takes what names nobody else.
    UPDATE audit_send_events SET sender_org = NULL
    WHERE sender_org = OLD.grn AND recipient_org <> OLD.grn;
    UPDATE audit_send_events SET recipient_org = NULL
    WHERE recipient_org = OLD.grn AND sender_org <> OLD.grn;
    UPDATE installation_endings SET kind = 'app_owner_deleted' WHERE owner_grn = OLD.grn AND with_owner;
    RETURN OLD;
END;
$$;
-- By its name it runs after orgs_hold_before_cascade, which takes the
-- locks a message in flight waits for in their order.
CREATE TRIGGER orgs_leave_nothing BEFORE DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION forget_deleted_org();

-- What the function reads by, while it holds the organization's row.
-- Building an index holds back writes to its table until this commits.
-- An index calls no function of this schema that calls another, as
-- grn_org does: it is built with neither on the path.
CREATE INDEX messages_recipient_org_idx ON messages (split_part(recipient_grn, '/', 1));
CREATE INDEX messages_sender_org_idx ON messages (split_part(sender_grn, '/', 1));
CREATE INDEX cowork_errand_events_org_idx ON cowork_errand_events (org_grn);
CREATE INDEX cowork_errands_org_idx ON cowork_errands (org_grn);
