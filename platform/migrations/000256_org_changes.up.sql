-- One table of what was changed in an organization (ADR-0473 decision
-- 9). This is the first of two releases: audit_change_events,
-- audit_connection_events, audit_skill_events and
-- audit_bot_reach_changes stay complete for the release before, and
-- the triggers below keep the two in step both ways. Each row holds
-- the other's ID, so none is carried back or twice. A server of this
-- release reads and writes org_changes alone.
--
-- What this does to stored rows: every row of the four is copied into
-- org_changes, with nobody known where the old row names nobody, and
-- gains the copy's ID.
SET LOCAL lock_timeout = '5s';

-- Accepting an invitation writes its row and then the membership, which
-- the release before records in audit_change_events. This takes the
-- locks in that order, so that the two cannot wait for each other.
LOCK TABLE invitations IN SHARE ROW EXCLUSIVE MODE;

CREATE TABLE org_changes (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- Left NULL by a writer, the trigger below reads who acted from
    -- the transaction's setting.
    actor_kind   text NOT NULL CHECK (actor_kind IN ('person', 'bot', 'machine', 'garam', 'unknown')),
    actor_grn    text,
    owner_grn    text,
    asked_by     text[],
    session_id   text,
    -- The operationId that made the change; NULL where none is known,
    -- and then event says what was done.
    operation    text,
    event        text,
    kind         text NOT NULL,
    -- The thing's GRN; of a connection its name, of a skill its
    -- page's ID, as the tables they came from hold them.
    item         text,
    item_name    text,
    member_grn   text,
    changed      text[],
    before       jsonb,
    after        jsonb,
    turn_start   text,
    turn_outside boolean,
    undone_by    bigint REFERENCES org_changes (id) ON DELETE SET NULL,
    -- One request's writes of one thing are one row.
    request_id   text,
    -- The row's ID in the one of the four tables its event names.
    old_id       bigint,
    -- Whether the row was brought from one of the four.
    carried      boolean NOT NULL DEFAULT false,
    -- The row a request made this line by inserting, while it is the
    -- one row the line is of.
    made         text,
    CONSTRAINT org_changes_says_what CHECK (operation IS NOT NULL OR event IS NOT NULL)
);
CREATE INDEX org_changes_org_idx ON org_changes (org_grn, at DESC, id DESC);
CREATE UNIQUE INDEX org_changes_request_idx ON org_changes (request_id, kind, item, member_grn)
    NULLS NOT DISTINCT WHERE request_id IS NOT NULL AND event IS NULL;
CREATE INDEX org_changes_unknown_idx ON org_changes (actor_kind) WHERE actor_kind = 'unknown' AND NOT carried;
-- Deleting an organization's rows asks of each which row names it.
CREATE INDEX org_changes_undone_idx ON org_changes (undone_by) WHERE undone_by IS NOT NULL;

-- What the server says of the request the transaction serves, or NULL.
CREATE FUNCTION org_change_setting() RETURNS jsonb LANGUAGE sql STABLE AS $$
    SELECT nullif(current_setting('garam.change', true), '')::jsonb
$$;

-- Fills who acted, and writes a row of a kind the four tables hold to
-- its table as well. A write never fails for an actor nobody set; a
-- tests' database alone sets garam.require_actor, so that a way that
-- forgot is found before a release.
CREATE FUNCTION org_change_written() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    s jsonb := org_change_setting();
BEGIN
    NEW.carried := NEW.old_id IS NOT NULL;
    IF NEW.old_id IS NULL THEN
        IF NEW.actor_kind IS NULL THEN
            NEW.actor_kind := coalesce(s ->> 'actorKind', 'unknown');
            NEW.actor_grn := s ->> 'actor';
            NEW.owner_grn := s ->> 'owner';
        END IF;
        -- What garam does by itself while a request is served is no
        -- part of what that request did.
        IF NEW.actor_kind <> 'garam' OR s ->> 'actorKind' = 'garam' THEN
            NEW.operation := coalesce(NEW.operation, s ->> 'operation');
            NEW.session_id := s ->> 'session';
            NEW.request_id := s ->> 'request';
            IF s ? 'changed' THEN
                NEW.changed := ARRAY(SELECT jsonb_array_elements_text(s -> 'changed'));
            END IF;
        END IF;
        IF NEW.actor_kind = 'unknown' AND current_setting('garam.require_actor', true) = 'on' THEN
            RAISE EXCEPTION 'org_changes: nobody is set as having made % %', NEW.kind, NEW.event;
        END IF;
    END IF;

    IF NEW.old_id IS NULL THEN
        IF NEW.event IN ('org_created', 'member_added', 'member_removed',
                'member_role_changed', 'member_suspended', 'member_resumed') THEN
            INSERT INTO audit_change_events (org_grn, subject_grn, change, role_before, role_after, recorded_at, org_change_id)
            VALUES (NEW.org_grn, NEW.item, NEW.event, NEW.before ->> 'role', NEW.after ->> 'role', NEW.at, NEW.id)
            RETURNING id INTO NEW.old_id;
        ELSIF NEW.event IN ('connected', 'reconnected', 'disconnected', 'allow_list_changed', 'reconnect_needed') THEN
            INSERT INTO audit_connection_events (org_grn, connection, event, actor, at, org_change_id)
            VALUES (NEW.org_grn, NEW.item, NEW.event, NEW.actor_grn, NEW.at, NEW.id)
            RETURNING id INTO NEW.old_id;
        ELSIF NEW.event IN ('skill_applied', 'skill_changed', 'skill_deleted') THEN
            INSERT INTO audit_skill_events (org_grn, page_id, version, event, at, org_change_id)
            VALUES (NEW.org_grn, NEW.item::uuid, (NEW.after ->> 'version')::integer,
                substr(NEW.event, length('skill_') + 1), NEW.at, NEW.id)
            RETURNING id INTO NEW.old_id;
        ELSIF NEW.event = 'bot_reach_changed' THEN
            -- The old table names an actor in every row; where nobody
            -- is known the organization stands there.
            INSERT INTO audit_bot_reach_changes (org_grn, actor_grn, bot_internet, bot_hosts, recorded_at, org_change_id)
            VALUES (NEW.org_grn, coalesce(NEW.actor_grn, NEW.org_grn), NEW.after ->> 'botInternet',
                ARRAY(SELECT jsonb_array_elements_text(NEW.after -> 'botHosts')), NEW.at, NEW.id)
            RETURNING id INTO NEW.old_id;
        END IF;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER org_change_written BEFORE INSERT ON org_changes
    FOR EACH ROW EXECUTE FUNCTION org_change_written();

-- What a row held of the thing before or after a write: the columns a
-- reader of the log is told of, under the names the API answers.
CREATE FUNCTION org_change_values(r jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'role', r -> 'role',
        'roles', r -> 'roles',
        'state', coalesce(r -> 'state', r -> 'status'),
        'on', r -> 'switched_on',
        'version', r -> 'version',
        'name', r -> 'name',
        'place', coalesce(r -> 'parent_grn', r -> 'resource_grn')))
$$;

-- One row for each thing a request writes, of the tables the server
-- names for its operation. TG_ARGV[0] is the column the thing is
-- identified by and TG_ARGV[1], where there is one, the columns of what
-- of it the row is, such as who was put into or taken out of it.
-- TG_ARGV[2] is 'set' where a write may delete rows and insert them
-- again: there a line says what came and went, and nothing of a row
-- that stayed. A write of the row's bookkeeping alone is none, and what
-- a bot reaches is written by the server.
CREATE FUNCTION org_change_of_row() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    s jsonb := org_change_setting();
    was jsonb;
    now_is jsonb;
    r jsonb;
    org text;
    thing text;
    part text;
    row_key text;
    is_set boolean := coalesce(TG_ARGV[2] = 'set', false);
    before_values jsonb;
    after_values jsonb;
BEGIN
    IF s IS NULL OR NOT coalesce(s -> 'tables' ? TG_TABLE_NAME, false) THEN
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        was := to_jsonb(OLD) - '{updated_at,bot_internet,bot_hosts}'::text[];
    END IF;
    IF TG_OP <> 'DELETE' THEN
        now_is := to_jsonb(NEW) - '{updated_at,bot_internet,bot_hosts}'::text[];
    END IF;
    IF was = now_is THEN
        RETURN NULL;
    END IF;
    r := coalesce(now_is, was);
    org := coalesce(r ->> 'org_grn', s ->> 'org');
    IF org IS NULL OR NOT EXISTS (SELECT 1 FROM orgs WHERE grn = org) THEN
        RETURN NULL;
    END IF;
    thing := coalesce(s ->> 'item', r ->> TG_ARGV[0]);
    SELECT string_agg(r ->> name, ' ' ORDER BY ord) INTO part
    FROM unnest(string_to_array(TG_ARGV[1], ',')) WITH ORDINALITY AS u(name, ord);
    row_key := concat_ws(' ', TG_TABLE_NAME, coalesce(r ->> 'id', r ->> 'grn', r ->> TG_ARGV[0]), part);
    before_values := org_change_values(was);
    after_values := org_change_values(now_is);
    IF TG_OP = 'UPDATE' THEN
        SELECT coalesce(jsonb_object_agg(key, value), '{}') INTO before_values
        FROM jsonb_each(org_change_values(was))
        WHERE value IS DISTINCT FROM org_change_values(now_is) -> key;
        SELECT coalesce(jsonb_object_agg(key, value), '{}') INTO after_values
        FROM jsonb_each(org_change_values(now_is))
        WHERE value IS DISTINCT FROM org_change_values(was) -> key;
        IF is_set AND before_values = '{}' AND after_values = '{}' THEN
            RETURN NULL;
        END IF;
    ELSIF is_set THEN
        -- A row with no value of its own says that it was there.
        IF TG_OP = 'INSERT' AND after_values = '{}' THEN
            after_values := '{"state": "present"}';
        ELSIF TG_OP = 'DELETE' AND before_values = '{}' THEN
            before_values := '{"state": "present"}';
        END IF;
    END IF;

    IF TG_OP = 'DELETE' THEN
        -- What the request made and took away again did not happen.
        DELETE FROM org_changes c WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind'
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part AND c.made = row_key;
        IF FOUND THEN
            RETURN NULL;
        END IF;
        -- What it changed and then took away is left as it was first,
        -- with nothing after.
        UPDATE org_changes c SET after = NULL,
            before = nullif(before_values || coalesce(c.before, '{}'), '{}')
        WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind' AND c.event IS NULL
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part;
        IF FOUND THEN
            RETURN NULL;
        END IF;
    END IF;

    INSERT INTO org_changes AS c (org_grn, kind, item, item_name, member_grn, before, after, made)
    VALUES (org, s ->> 'kind', thing, r ->> 'name', part,
        nullif(before_values, '{}'), nullif(after_values, '{}'),
        CASE WHEN TG_OP = 'INSERT' THEN row_key END)
    ON CONFLICT (request_id, kind, item, member_grn) WHERE request_id IS NOT NULL AND event IS NULL
    DO UPDATE SET
        item_name = coalesce(excluded.item_name, c.item_name),
        before = nullif(coalesce(excluded.before, '{}') || coalesce(c.before, '{}'), '{}'),
        after = nullif(coalesce(c.after, '{}') || coalesce(excluded.after, '{}'), '{}'),
        made = CASE WHEN excluded.made IS NULL OR c.made = excluded.made THEN c.made END;
    IF is_set THEN
        DELETE FROM org_changes c WHERE c.request_id = s ->> 'request' AND c.kind = s ->> 'kind'
            AND c.item = thing AND c.member_grn IS NOT DISTINCT FROM part AND c.before = c.after;
    END IF;
    RETURN NULL;
END
$$;

-- An expired invitation that is cleared away is garam's own act,
-- whichever request's statement clears it, except the request that
-- revokes it.
CREATE FUNCTION org_change_invitation_expired() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, event, kind, item, actor_kind)
    SELECT OLD.org_grn, 'invitation_expired', 'members', OLD.id::text, 'garam'
    WHERE EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn);
    RETURN NULL;
END
$$;

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE ON invitations
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_invitation_expired AFTER DELETE ON invitations
    FOR EACH ROW WHEN (OLD.expires_at <= now() AND OLD.accepted_at IS NULL
        AND org_change_setting() ->> 'operation' IS DISTINCT FROM 'revokeInvitation')
    EXECUTE FUNCTION org_change_invitation_expired();

CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON app_keys
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('app_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON apps
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('instance_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_looks
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_seat_requests
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('seat_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_seat_rights
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('seat_grn', 'kind,resource,role', 'set');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_seat_teams
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('seat_grn', 'group_grn', 'set');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_seat_terms
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('seat_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_seats
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bot_switch_offs
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('bot_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON bots
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON contact_intros
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('entry_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON group_grants
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('group_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON group_members
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('group_grn', 'member_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON groups
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON installations
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON instance_keys
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('instance_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON instance_registration_tokens
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('instance_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON instances
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON operator_delegations
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('operator_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON operator_keys
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('operator_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON operators
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON org_mail
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON org_skill_acceptances
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('bot_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON org_trust_policies
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('org_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON orgs
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON plugin_references
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('repository', NULL, 'set');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON plugin_registry_credentials
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('host');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON product_items
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON product_processes
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON products
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON project_members
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('project_grn', 'member_grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('grn');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON store_files
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
CREATE TRIGGER org_change_of_row AFTER INSERT OR UPDATE OR DELETE ON store_order_messages
    FOR EACH ROW EXECUTE FUNCTION org_change_of_row('id');
-- A revoked invitation is one deleted before it expired, or one a
-- request revokes.
CREATE TRIGGER org_change_of_revocation AFTER DELETE ON invitations
    FOR EACH ROW WHEN (OLD.expires_at > now() OR org_change_setting() ->> 'operation' = 'revokeInvitation')
    EXECUTE FUNCTION org_change_of_row('id');

-- The four tables are locked from here, after every recorded table has
-- its trigger.
ALTER TABLE audit_change_events ADD COLUMN org_change_id bigint;
ALTER TABLE audit_connection_events ADD COLUMN org_change_id bigint;
ALTER TABLE audit_skill_events ADD COLUMN org_change_id bigint;
ALTER TABLE audit_bot_reach_changes ADD COLUMN org_change_id bigint;

-- A row a server of the release before writes to one of the four is
-- carried over. org_change_id is set where the row was written from
-- org_changes, which is not carried back.
CREATE FUNCTION org_change_from_member_event() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, at, event, kind, item, before, after, old_id, actor_kind)
    VALUES (NEW.org_grn, NEW.recorded_at, NEW.change,
        CASE WHEN NEW.change = 'org_created' THEN 'organization' ELSE 'members' END,
        NEW.subject_grn,
        CASE WHEN NEW.role_before IS NOT NULL THEN jsonb_build_object('role', NEW.role_before) END,
        CASE WHEN NEW.role_after IS NOT NULL THEN jsonb_build_object('role', NEW.role_after) END,
        NEW.id, 'unknown')
    RETURNING id INTO NEW.org_change_id;
    RETURN NEW;
END
$$;

CREATE FUNCTION org_change_from_connection_event() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, at, event, kind, item, old_id, actor_kind, actor_grn)
    VALUES (NEW.org_grn, NEW.at, NEW.event, 'connectors', NEW.connection, NEW.id,
        CASE WHEN NEW.actor IS NULL THEN 'garam' ELSE 'person' END, NEW.actor)
    RETURNING id INTO NEW.org_change_id;
    RETURN NEW;
END
$$;

CREATE FUNCTION org_change_from_skill_event() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, at, event, kind, item, after, old_id, actor_kind)
    VALUES (NEW.org_grn, NEW.at, 'skill_' || NEW.event, 'skills', NEW.page_id::text,
        jsonb_build_object('version', NEW.version), NEW.id, 'unknown')
    RETURNING id INTO NEW.org_change_id;
    RETURN NEW;
END
$$;

CREATE FUNCTION org_change_from_bot_reach() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, at, event, kind, item, after, old_id, actor_kind, actor_grn)
    VALUES (NEW.org_grn, NEW.recorded_at, 'bot_reach_changed', 'organization', NEW.org_grn,
        jsonb_build_object('botInternet', NEW.bot_internet, 'botHosts', NEW.bot_hosts),
        NEW.id, 'person', NEW.actor_grn)
    RETURNING id INTO NEW.org_change_id;
    RETURN NEW;
END
$$;

-- The triggers are there before what the four hold is copied.
CREATE TRIGGER org_change_carried BEFORE INSERT ON audit_change_events
    FOR EACH ROW WHEN (NEW.org_change_id IS NULL) EXECUTE FUNCTION org_change_from_member_event();
CREATE TRIGGER org_change_carried BEFORE INSERT ON audit_connection_events
    FOR EACH ROW WHEN (NEW.org_change_id IS NULL) EXECUTE FUNCTION org_change_from_connection_event();
CREATE TRIGGER org_change_carried BEFORE INSERT ON audit_skill_events
    FOR EACH ROW WHEN (NEW.org_change_id IS NULL) EXECUTE FUNCTION org_change_from_skill_event();
CREATE TRIGGER org_change_carried BEFORE INSERT ON audit_bot_reach_changes
    FOR EACH ROW WHEN (NEW.org_change_id IS NULL) EXECUTE FUNCTION org_change_from_bot_reach();

INSERT INTO org_changes (org_grn, at, event, kind, item, before, after, old_id, actor_kind)
SELECT org_grn, recorded_at, change,
    CASE WHEN change = 'org_created' THEN 'organization' ELSE 'members' END,
    subject_grn,
    CASE WHEN role_before IS NOT NULL THEN jsonb_build_object('role', role_before) END,
    CASE WHEN role_after IS NOT NULL THEN jsonb_build_object('role', role_after) END,
    id, 'unknown'
FROM audit_change_events ORDER BY id;

INSERT INTO org_changes (org_grn, at, event, kind, item, old_id, actor_kind, actor_grn)
SELECT org_grn, at, event, 'connectors', connection, id,
    CASE WHEN actor IS NULL THEN 'garam' ELSE 'person' END, actor
FROM audit_connection_events ORDER BY id;

INSERT INTO org_changes (org_grn, at, event, kind, item, after, old_id, actor_kind)
SELECT org_grn, at, 'skill_' || event, 'skills', page_id::text, jsonb_build_object('version', version), id, 'unknown'
FROM audit_skill_events ORDER BY id;

INSERT INTO org_changes (org_grn, at, event, kind, item, after, old_id, actor_kind, actor_grn)
SELECT org_grn, recorded_at, 'bot_reach_changed', 'organization', org_grn,
    jsonb_build_object('botInternet', bot_internet, 'botHosts', bot_hosts), id, 'person', actor_grn
FROM audit_bot_reach_changes ORDER BY id;

UPDATE audit_change_events o SET org_change_id = c.id FROM org_changes c
WHERE c.old_id = o.id AND c.event IN ('org_created', 'member_added', 'member_removed',
    'member_role_changed', 'member_suspended', 'member_resumed');
UPDATE audit_connection_events o SET org_change_id = c.id FROM org_changes c
WHERE c.old_id = o.id AND c.event IN ('connected', 'reconnected', 'disconnected', 'allow_list_changed', 'reconnect_needed');
UPDATE audit_skill_events o SET org_change_id = c.id FROM org_changes c
WHERE c.old_id = o.id AND c.event IN ('skill_applied', 'skill_changed', 'skill_deleted');
UPDATE audit_bot_reach_changes o SET org_change_id = c.id FROM org_changes c
WHERE c.old_id = o.id AND c.event = 'bot_reach_changed';

-- The triggers of ADR-0201 write their rows to org_changes, which
-- writes audit_change_events.
CREATE OR REPLACE FUNCTION audit_org_created() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO org_changes (org_grn, event, kind, item)
    VALUES (NEW.grn, 'org_created', 'organization', NEW.grn);
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION audit_member_changed() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO org_changes (org_grn, event, kind, item, after)
        VALUES (NEW.org_grn, 'member_added', 'members', NEW.user_grn, jsonb_build_object('role', NEW.role));
    ELSIF TG_OP = 'UPDATE' THEN
        IF NEW.role IS DISTINCT FROM OLD.role THEN
            INSERT INTO org_changes (org_grn, event, kind, item, before, after)
            VALUES (NEW.org_grn, 'member_role_changed', 'members', NEW.user_grn,
                jsonb_build_object('role', OLD.role), jsonb_build_object('role', NEW.role));
        END IF;
        IF NEW.suspended_at IS NOT NULL
            AND (OLD.suspended_at IS NULL OR OLD.suspended_by_deletion AND NOT NEW.suspended_by_deletion) THEN
            INSERT INTO org_changes (org_grn, event, kind, item, before, after)
            VALUES (NEW.org_grn, 'member_suspended', 'members', NEW.user_grn,
                jsonb_build_object('role', NEW.role), jsonb_build_object('role', NEW.role, 'state', 'suspended'));
        ELSIF OLD.suspended_at IS NOT NULL AND NEW.suspended_at IS NULL THEN
            INSERT INTO org_changes (org_grn, event, kind, item, before, after)
            VALUES (NEW.org_grn, 'member_resumed', 'members', NEW.user_grn,
                jsonb_build_object('role', NEW.role, 'state', 'suspended'), jsonb_build_object('role', NEW.role));
        END IF;
    ELSE
        -- A membership that goes because its organization does has
        -- no organization left to reference.
        INSERT INTO org_changes (org_grn, event, kind, item, before)
        SELECT OLD.org_grn, 'member_removed', 'members', OLD.user_grn, jsonb_build_object('role', OLD.role)
        WHERE EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn);
    END IF;
    RETURN NULL;
END
$$;
