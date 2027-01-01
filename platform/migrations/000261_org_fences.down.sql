-- What this does to stored rows: the counts of changes go, which
-- nothing of before reads.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION policy_outbox_track() RETURNS trigger
LANGUAGE plpgsql AS $$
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
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_registered_bot() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        PERFORM policy_outbox_mark('Iam::Bot', OLD.grn);
    ELSE
        PERFORM policy_outbox_mark('Iam::Bot', NEW.grn);
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_bot_link() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN to_jsonb(OLD) ELSE to_jsonb(NEW) END;
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF v_row->>'kind' = 'Bot' THEN
            PERFORM policy_outbox_mark('Iam::BotLink',
                'grn:' || split_part(split_part(v_row->>'instance_grn', '/', 1), ':', 2)
                || '/iam/bot/' || (v_row->>'id'));
        END IF;
    ELSE
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn');
    END IF;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_suspension() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_bot text;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    PERFORM policy_outbox_mark('Iam::RoleLink', NEW.org_grn || ' ' || NEW.user_grn);
    PERFORM policy_outbox_mark('Iam::User', NEW.user_grn);
    FOR v_bot IN
        SELECT grn FROM registered_bots
        WHERE org_grn = NEW.org_grn AND owner_grn = NEW.user_grn
    LOOP
        PERFORM policy_outbox_mark('Iam::Bot', v_bot);
        PERFORM policy_outbox_mark('Iam::BotLink', v_bot);
    END LOOP;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_team_link() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row group_grants%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::TeamLink', v_row.group_grn || ' ' || v_row.resource_grn);
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_owner_team() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row group_members%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Bot', r.grn)
    FROM registered_bots r
        JOIN group_members b ON b.member_grn = r.grn AND b.group_grn = v_row.group_grn
    WHERE r.owner_grn = v_row.member_grn;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION policy_outbox_track_owner_project() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row project_members%ROWTYPE;
BEGIN
    IF NOT (SELECT enabled FROM policy_feed) THEN
        RETURN NULL;
    END IF;
    v_row := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    PERFORM policy_outbox_mark('Iam::Bot', r.grn)
    FROM registered_bots r
        JOIN project_members b ON b.member_grn = r.grn AND b.project_grn = v_row.project_grn
    WHERE r.owner_grn = v_row.member_grn;
    RETURN NULL;
END
$$;

CREATE OR REPLACE FUNCTION bot_seats_of_member() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_member org_members;
    v_req    record;
BEGIN
    v_member := CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
    IF NOT EXISTS (SELECT 1 FROM orgs WHERE grn = v_member.org_grn) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));
        FOR v_req IN
            SELECT q.id, q.seat_grn, q.version FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn
            WHERE s.org_grn = OLD.org_grn AND q.member_grn = OLD.user_grn AND q.ended_at IS NULL AND q.bot_grn IS NULL
            ORDER BY q.seat_grn
        LOOP
            UPDATE bot_seat_requests SET ended_at = now(), ended_as = 'left' WHERE id = v_req.id;
            INSERT INTO bot_seat_moves (seat_grn, org_grn, what, version, request_id)
            VALUES (v_req.seat_grn, OLD.org_grn, 'left', v_req.version, v_req.id);
            PERFORM bot_seat_let_go(v_req.seat_grn);
        END LOOP;
        UPDATE registered_bots SET state = 'ended', ended_at = now()
        WHERE org_grn = OLD.org_grn AND owner_grn = OLD.user_grn AND state <> 'ended';
    END IF;
    PERFORM policy_outbox_mark('Iam::BotLink', b.grn) FROM registered_bots b
    WHERE b.org_grn = v_member.org_grn AND b.owner_grn = v_member.user_grn AND (SELECT enabled FROM policy_feed);
    RETURN NULL;
END
$$;

DROP INDEX project_members_member_idx;
DROP INDEX group_members_member_idx;
DROP FUNCTION org_near(text, text[]);
DROP TRIGGER groups_moved ON groups;
DROP FUNCTION org_team_moved();
DROP FUNCTION policy_outbox_mark(text, text, text);
DROP FUNCTION org_of_grn(text);
DROP TABLE org_marks;
DROP TABLE org_policy_writes;
DROP TABLE org_fences;
