-- What a change to an organization is held to (ADR-0473 decision 7).
--
-- What this does to stored rows: nothing. The tables are new and begin
-- empty, and policy_outbox gains no column. The api of before, which
-- runs beside the new one for a while, delivers marks without saying so
-- in org_marks: a mark that is gone from policy_outbox is on its way
-- no more, whatever its row here says.
SET LOCAL lock_timeout = '5s';

-- How often an organization was changed: the writes the policy service
-- was asked for, and the marks of who is in what. A row outlives its
-- organization, since a count that began again would be told as one
-- that was seen.
CREATE TABLE org_fences (
    org_grn       text   PRIMARY KEY,
    policy_writes bigint NOT NULL DEFAULT 0 CHECK (policy_writes >= 0),
    marks         bigint NOT NULL DEFAULT 0 CHECK (marks >= 0)
);

-- A write the policy service was asked for and has not answered. It
-- was counted as it began, and nobody waits for it past lapses_at.
CREATE TABLE org_policy_writes (
    id        uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_grn   text        NOT NULL,
    lapses_at timestamptz NOT NULL
);
CREATE INDEX org_policy_writes_org_idx ON org_policy_writes (org_grn);

-- What a membership, a team, a project or a role of the organization
-- marked for the policy service, and nothing that a page did. number is
-- the organization's count at the mark. generation is the mark's in
-- policy_outbox until it was carried, or refused for good. A row stays
-- for a minute after, so that a change that was asked about before it
-- finds it.
CREATE TABLE org_marks (
    org_grn     text        NOT NULL,
    entity_type text        NOT NULL,
    entity_id   text        NOT NULL,
    number      bigint      NOT NULL,
    generation  bigint,
    settled_at  timestamptz,
    PRIMARY KEY (org_grn, entity_type, entity_id),
    CHECK ((generation IS NULL) = (settled_at IS NOT NULL))
);
CREATE INDEX org_marks_entity_idx ON org_marks (entity_type, entity_id);
CREATE INDEX org_marks_settled_idx ON org_marks (settled_at) WHERE settled_at IS NOT NULL;

-- policy_outbox_mark for a change of who is in what in p_org.
CREATE FUNCTION policy_outbox_mark(p_type text, p_id text, p_org text) RETURNS void
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_number     bigint;
    v_generation bigint;
BEGIN
    INSERT INTO org_fences AS f (org_grn, marks) VALUES (p_org, 1)
    ON CONFLICT (org_grn) DO UPDATE SET marks = f.marks + 1
    RETURNING marks INTO v_number;
    PERFORM policy_outbox_mark(p_type, p_id);
    SELECT generation INTO STRICT v_generation FROM policy_outbox
    WHERE entity_type = p_type AND entity_id = p_id;
    INSERT INTO org_marks (org_grn, entity_type, entity_id, number, generation)
    VALUES (p_org, p_type, p_id, v_number, v_generation)
    ON CONFLICT (org_grn, entity_type, entity_id)
    DO UPDATE SET number = EXCLUDED.number, generation = EXCLUDED.generation, settled_at = NULL;
END
$$;

-- The organization a resource's GRN names.
CREATE FUNCTION org_of_grn(p_grn text) RETURNS text
LANGUAGE sql IMMUTABLE AS $$
    SELECT 'grn:root/iam/org/' || grn_org(p_grn)
$$;

-- A team that moves changes what stands above its members. The policy
-- service is not told of it, so its row here is settled from the start.
CREATE FUNCTION org_team_moved() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_number bigint;
BEGIN
    INSERT INTO org_fences AS f (org_grn, marks) VALUES (NEW.org_grn, 1)
    ON CONFLICT (org_grn) DO UPDATE SET marks = f.marks + 1
    RETURNING marks INTO v_number;
    INSERT INTO org_marks (org_grn, entity_type, entity_id, number, settled_at)
    VALUES (NEW.org_grn, 'parent', NEW.grn, v_number, clock_timestamp())
    ON CONFLICT (org_grn, entity_type, entity_id)
    DO UPDATE SET number = EXCLUDED.number, settled_at = EXCLUDED.settled_at;
    RETURN NULL;
END
$$;
CREATE TRIGGER groups_moved AFTER UPDATE OF parent_grn ON groups
    FOR EACH ROW WHEN (OLD.parent_grn IS DISTINCT FROM NEW.parent_grn)
    EXECUTE FUNCTION org_team_moved();

-- The functions that mark a change of who is in what name the
-- organization. A bot of a cluster names none yet: its writes do not hold
-- the organization's lock.
CREATE OR REPLACE FUNCTION policy_outbox_track() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_row jsonb;
    v_member text;
    v_old jsonb;
    v_org text;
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
                PERFORM policy_outbox_mark('Iam::Team', v_row->>'grn', v_row->>'org_grn');
            END IF;
            IF TG_OP <> 'UPDATE'
               OR (v_old->'roles') IS DISTINCT FROM (v_row->'roles') THEN
                PERFORM policy_outbox_mark('Iam::ScopedRoleLink', v_row->>'grn', v_row->>'org_grn');
            END IF;
        WHEN 'projects' THEN
            IF TG_OP <> 'UPDATE' THEN
                PERFORM policy_outbox_mark('Iam::Project', v_row->>'grn', v_row->>'org_grn');
            END IF;
            IF TG_OP <> 'UPDATE'
               OR (v_old->'roles') IS DISTINCT FROM (v_row->'roles') THEN
                PERFORM policy_outbox_mark('Iam::ScopedRoleLink', v_row->>'grn', v_row->>'org_grn');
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
                (v_row->>'org_grn') || ' ' || (v_row->>'user_grn'), v_row->>'org_grn');
            IF TG_OP <> 'UPDATE' THEN
                PERFORM policy_outbox_mark('Iam::User', v_row->>'user_grn', v_row->>'org_grn');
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
            -- Read from the GRN: a team that is deleted is gone now.
            v_org := org_of_grn(COALESCE(v_row->>'group_grn', v_row->>'project_grn'));
            IF grn_service(v_member) = 'iam' THEN
                CASE grn_type(v_member)
                    WHEN 'user' THEN PERFORM policy_outbox_mark('Iam::User', v_member, v_org);
                    WHEN 'bot' THEN PERFORM policy_outbox_mark('Iam::Bot', v_member, v_org);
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
        PERFORM policy_outbox_mark('Iam::Bot', OLD.grn, OLD.org_grn);
    ELSE
        PERFORM policy_outbox_mark('Iam::Bot', NEW.grn, NEW.org_grn);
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
    ELSIF TG_TABLE_NAME = 'registered_bots' THEN
        PERFORM policy_outbox_mark('Iam::BotLink', v_row->>'grn', v_row->>'org_grn');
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
    PERFORM policy_outbox_mark('Iam::RoleLink', NEW.org_grn || ' ' || NEW.user_grn, NEW.org_grn);
    PERFORM policy_outbox_mark('Iam::User', NEW.user_grn, NEW.org_grn);
    FOR v_bot IN
        SELECT grn FROM registered_bots
        WHERE org_grn = NEW.org_grn AND owner_grn = NEW.user_grn
    LOOP
        PERFORM policy_outbox_mark('Iam::Bot', v_bot, NEW.org_grn);
        PERFORM policy_outbox_mark('Iam::BotLink', v_bot, NEW.org_grn);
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
    PERFORM policy_outbox_mark('Iam::TeamLink', v_row.group_grn || ' ' || v_row.resource_grn, org_of_grn(v_row.group_grn));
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
    PERFORM policy_outbox_mark('Iam::Bot', r.grn, r.org_grn)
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
    PERFORM policy_outbox_mark('Iam::Bot', r.grn, r.org_grn)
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
    PERFORM policy_outbox_mark('Iam::BotLink', b.grn, b.org_grn) FROM registered_bots b
    WHERE b.org_grn = v_member.org_grn AND b.owner_grn = v_member.user_grn AND (SELECT enabled FROM policy_feed);
    RETURN NULL;
END
$$;

-- Those named, the teams and projects of p_org they are in, and the
-- teams above those. It is read under the organization's lock.
CREATE INDEX group_members_member_idx ON group_members (member_grn);
CREATE INDEX project_members_member_idx ON project_members (member_grn);
CREATE FUNCTION org_near(p_org text, p_of text[]) RETURNS SETOF text
LANGUAGE sql STABLE AS $$
    WITH RECURSIVE near (grn) AS (
        SELECT unnest(p_of)
        UNION
        SELECT a.grn FROM near n CROSS JOIN LATERAL (
            SELECT m.group_grn AS grn FROM group_members m WHERE m.member_grn = n.grn
            UNION ALL
            SELECT m.project_grn FROM project_members m WHERE m.member_grn = n.grn
            UNION ALL
            SELECT g.parent_grn FROM groups g WHERE g.grn = n.grn AND g.parent_grn IS NOT NULL
        ) a WHERE org_of_grn(a.grn) = p_org
    )
    SELECT grn FROM near WHERE grn <> p_org
$$;
