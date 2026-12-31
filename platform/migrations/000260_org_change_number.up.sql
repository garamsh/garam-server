-- A change's number can be drawn before its row is written (ADR-0473
-- decision 9): the server writes to the policy service under it first.

CREATE OR REPLACE FUNCTION org_change_written() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    s jsonb := org_change_setting();
BEGIN
    NEW.carried := NEW.old_id IS NOT NULL;
    IF NEW.old_id IS NULL THEN
        -- The number the server drew for the request's next change, so
        -- that what it wrote elsewhere first names this row.
        IF NEW.event IS NULL AND s ? 'number'
                AND NOT EXISTS (SELECT 1 FROM org_changes WHERE id = (s ->> 'number')::bigint) THEN
            NEW.id := (s ->> 'number')::bigint;
        END IF;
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
