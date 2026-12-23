-- The seats an organization keeps for its members' bots (ADR-0393). A
-- seat is a row of its own, its words are kept by version, and the bot
-- in it is a registration, as before.
--
-- What this does to stored rows: each registration that is active gets
-- a filled seat and each requested one an applied seat, with the name
-- and the SOUL both sides had (decision 12). A seat has its
-- registration's identifier without `reg-`, which is the address its
-- bot is written to already. No bot's GRN, team, task or mail is
-- written. bot_memory_owners is filled from the registrations, and from
-- the audit where a member who left took theirs with them.
--
-- The app and the servers of before go on writing registrations, so
-- bot_seat_follow keeps the seat of each in step with it.
SET LOCAL lock_timeout = '5s';
LOCK TABLE org_members, group_members, registered_bots IN SHARE ROW EXCLUSIVE MODE;

CREATE TABLE bot_seats (
    grn                text PRIMARY KEY CHECK (grn LIKE 'grn:%/iam/seat/%'),
    org_grn            text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    state              text NOT NULL CHECK (state IN ('open', 'asked', 'applied', 'filled')),
    -- The last version of its terms.
    version            integer NOT NULL CHECK (version >= 1),
    keeper_grn         text,
    -- Whether every member may read the instructions while it is open.
    instructions_shown boolean NOT NULL,
    -- An application made it and no bot was ever in it, so it goes with
    -- the application.
    provisional        boolean NOT NULL DEFAULT false,
    bot_grn            text UNIQUE,
    accepted_version   integer,
    -- The later version the bot's owner declined.
    declined_version   integer,
    -- The PC the bot runs on, by its owner's word. Null until one says so.
    pc_id              text CHECK (char_length(pc_id) BETWEEN 1 AND 64),
    pc_name            text CHECK (char_length(pc_name) BETWEEN 1 AND 128),
    filled_at          timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CHECK ((state = 'filled') = (bot_grn IS NOT NULL)),
    CHECK ((bot_grn IS NULL) = (accepted_version IS NULL)),
    CHECK ((bot_grn IS NULL) = (filled_at IS NULL)),
    CHECK (bot_grn IS NOT NULL OR (declined_version IS NULL AND pc_id IS NULL)),
    CHECK ((pc_id IS NULL) = (pc_name IS NULL)),
    CHECK (NOT provisional OR state = 'applied')
);
CREATE INDEX bot_seats_org_idx ON bot_seats (org_grn);

-- What both sides agree to, by version. A row is never rewritten.
CREATE TABLE bot_seat_terms (
    seat_grn     text NOT NULL REFERENCES bot_seats (grn) ON DELETE CASCADE,
    version      integer NOT NULL CHECK (version >= 1),
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128),
    job          text NOT NULL CHECK (char_length(job) <= 128),
    instructions text NOT NULL CHECK (char_length(instructions) BETWEEN 1 AND 65536),
    written_by   text NOT NULL,
    -- They are a member's words for their own bot, and not the
    -- organization's.
    by_member    boolean NOT NULL,
    written_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (seat_grn, version)
);

-- Each request of the organization's to a member, and each application
-- of a member's. `version` is that of the terms it is for, and follows
-- them while it is live. `bot_grn` is the bot an acceptance made, or the
-- registration an application of before is.
CREATE TABLE bot_seat_requests (
    id         text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    seat_grn   text NOT NULL REFERENCES bot_seats (grn) ON DELETE CASCADE,
    began      text NOT NULL CHECK (began IN ('organization', 'member')),
    member_grn text NOT NULL,
    version    integer NOT NULL CHECK (version >= 1),
    -- Who asked or approved for the organization.
    by_grn     text,
    bot_grn    text,
    -- The PC that accepted it.
    pc_id      text,
    made_at    timestamptz NOT NULL DEFAULT now(),
    ended_at   timestamptz,
    ended_as   text CHECK (ended_as IN ('accepted', 'approved', 'declined', 'taken_back', 'left', 'ended')),
    CHECK ((ended_at IS NULL) = (ended_as IS NULL))
);
CREATE UNIQUE INDEX bot_seat_requests_live_idx ON bot_seat_requests (seat_grn) WHERE ended_at IS NULL;
CREATE INDEX bot_seat_requests_member_idx ON bot_seat_requests (member_grn) WHERE ended_at IS NULL;
CREATE INDEX bot_seat_requests_bot_idx ON bot_seat_requests (bot_grn) WHERE bot_grn IS NOT NULL;

-- The teams a seat is shown in. No decision reads them: a bot is given
-- a team by its own row of group_members (decision 5).
CREATE TABLE bot_seat_teams (
    seat_grn  text NOT NULL REFERENCES bot_seats (grn) ON DELETE CASCADE,
    group_grn text NOT NULL REFERENCES groups (grn) ON DELETE CASCADE,
    PRIMARY KEY (seat_grn, group_grn)
);
CREATE INDEX bot_seat_teams_group_idx ON bot_seat_teams (group_grn);

-- Who did what to a seat and when, with none of its words. It stays when
-- the seat goes, so an address is not drawn again. `by_grn` is null
-- where nobody is known: an app or a server of before did it, or a
-- member's leaving did, which may have been their own or a removal.
CREATE TABLE bot_seat_moves (
    id         bigint PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
    seat_grn   text NOT NULL,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    what       text NOT NULL CHECK (what IN (
        'made', 'asked', 'applied', 'approved', 'accepted', 'declined', 'taken_back',
        'terms_changed', 'terms_accepted', 'terms_declined', 'pc_changed', 'shown', 'hidden',
        'team_added', 'team_removed', 'keeper_changed',
        'removed', 'left', 'deleted')),
    by_grn     text,
    -- The team or the keeper a change names.
    about_grn  text,
    version    integer,
    request_id text,
    bot_grn    text,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bot_seat_moves_seat_idx ON bot_seat_moves (seat_grn, id);
CREATE INDEX bot_seat_moves_org_idx ON bot_seat_moves (org_grn);

-- A registration names the seat it is or was in, and what that is for.
-- It ends when its member leaves and is not deleted (decision 7), so its
-- organization and its owner hold it, and no membership.
ALTER TABLE registered_bots
    ADD COLUMN seat_grn text,
    ADD COLUMN job text NOT NULL DEFAULT '' CHECK (char_length(job) <= 128),
    DROP CONSTRAINT registered_bots_org_grn_owner_grn_fkey,
    ADD CONSTRAINT registered_bots_org_grn_fkey FOREIGN KEY (org_grn) REFERENCES orgs (grn) ON DELETE CASCADE,
    ADD CONSTRAINT registered_bots_owner_grn_fkey FOREIGN KEY (owner_grn) REFERENCES users (grn) ON DELETE CASCADE;
CREATE INDEX registered_bots_person_idx ON registered_bots (owner_grn);

-- Whose the memory of a registered bot is, kept apart from the
-- registration (decision 10). Deleting the person deletes the memory.
CREATE TABLE bot_memory_owners (
    bot_grn   text PRIMARY KEY,
    org_grn   text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    owner_grn text NOT NULL REFERENCES users (grn) ON DELETE CASCADE
);
CREATE INDEX bot_memory_owners_person_idx ON bot_memory_owners (owner_grn);

CREATE FUNCTION bot_memory_clear() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        PERFORM pg_advisory_xact_lock(hashtextextended(OLD.org_grn, 0));
        DELETE FROM cowork_nodes h USING cowork_nodes m
        WHERE m.org_grn = OLD.org_grn AND m.reserved = 'memory' AND h.parent_id = m.id AND h.author_grn = OLD.bot_grn;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_memory_clear AFTER DELETE ON bot_memory_owners
    FOR EACH ROW EXECUTE FUNCTION bot_memory_clear();

INSERT INTO bot_memory_owners (bot_grn, org_grn, owner_grn) SELECT grn, org_grn, owner_grn FROM registered_bots;
-- A member who left took their registrations with them, and the memory
-- stayed with nobody named. Each token drawn for such a bot, and each
-- message it sent, was recorded with whom it acted for. One the audit
-- names nobody or two for stays as it is, and is nobody's to read.
WITH unnamed AS (
    SELECT DISTINCT h.author_grn AS bot, h.org_grn
    FROM cowork_nodes m JOIN cowork_nodes h ON h.parent_id = m.id
    WHERE m.reserved = 'memory' AND bot_is(h.author_grn, 'registered')
      AND NOT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = h.author_grn)
), said AS (
    SELECT n.bot, n.org_grn, e.owner_grn FROM unnamed n
        JOIN audit_credential_events e ON e.org_grn = n.org_grn AND e.subject_grn = n.bot AND e.owner_grn IS NOT NULL
    UNION
    SELECT n.bot, n.org_grn, e.owner_grn FROM unnamed n
        JOIN audit_send_events e ON e.sender_org = n.org_grn AND e.sender_grn = n.bot AND e.owner_grn IS NOT NULL
)
INSERT INTO bot_memory_owners (bot_grn, org_grn, owner_grn)
SELECT s.bot, s.org_grn, min(s.owner_grn) FROM said s JOIN users u ON u.grn = s.owner_grn
GROUP BY s.bot, s.org_grn HAVING count(*) = 1
   AND (SELECT count(*) FROM said o WHERE o.bot = s.bot) = 1;

CREATE OR REPLACE FUNCTION policy_document_restrict_state(p_id text)
 RETURNS TABLE(listed boolean, home_bot text, home_owner text)
 LANGUAGE sql
 STABLE
AS $function$
    SELECT n.listed_only,
           CASE WHEN m.id IS NOT NULL THEN n.author_grn END,
           CASE WHEN m.id IS NOT NULL THEN (SELECT o.owner_grn FROM bot_memory_owners o WHERE o.bot_grn = n.author_grn) END
    FROM cowork_nodes n
        LEFT JOIN cowork_nodes m ON m.id = n.parent_id AND m.reserved = 'memory'
    WHERE n.id = cowork_document_id(split_part(p_id, ' ', 2))
$function$;
SELECT policy_outbox_mark('Iam::DocumentAccess', 'restrict ' || cowork_document_grn(h.org_grn, h.id))
FROM bot_memory_owners o
    JOIN cowork_nodes m ON m.org_grn = o.org_grn AND m.reserved = 'memory'
    JOIN cowork_nodes h ON h.parent_id = m.id AND h.author_grn = o.bot_grn
WHERE (SELECT enabled FROM policy_feed)
  AND NOT EXISTS (SELECT 1 FROM registered_bots b WHERE b.grn = o.bot_grn);

-- Who left holds nothing of a bot they registered. Their registration
-- was deleted with their membership before, and ends now.
CREATE OR REPLACE FUNCTION policy_bot_link_state(p_id text)
 RETURNS TABLE(worker boolean, owner text)
 LANGUAGE sql
 STABLE
AS $function$
    SELECT
        EXISTS (SELECT 1 FROM bots WHERE grn = p_id AND bot_is(grn, 'recorded'))
        OR EXISTS (SELECT 1 FROM placed_bots WHERE id = split_part(p_id, '/', 4) AND grn = p_id)
        OR EXISTS (SELECT 1 FROM registered_bots r
                   WHERE r.grn = p_id AND r.state = 'active'
                     AND NOT principal_suspended(r.org_grn, p_id)),
        (SELECT r.owner_grn FROM registered_bots r
             JOIN org_members m ON m.org_grn = r.org_grn AND m.user_grn = r.owner_grn
         WHERE r.grn = p_id AND m.suspended_at IS NULL)
$function$;

-- How many bots, requests and applications a member has open in an
-- organization, and how many registrations are kept of theirs. A
-- request that is a registration of before is one and not two.
CREATE FUNCTION bot_seats_held(p_org text, p_member text) RETURNS TABLE (open integer, total integer)
LANGUAGE sql STABLE AS $$
    SELECT ((SELECT count(*) FROM registered_bots b
             WHERE b.org_grn = p_org AND b.owner_grn = p_member AND b.state <> 'ended')
          + (SELECT count(*) FROM bot_seat_requests q JOIN bot_seats s ON s.grn = q.seat_grn
             WHERE s.org_grn = p_org AND q.member_grn = p_member AND q.ended_at IS NULL AND q.bot_grn IS NULL))::integer,
           (SELECT count(*) FROM registered_bots b WHERE b.org_grn = p_org AND b.owner_grn = p_member)::integer
$$;

-- Whether an application of before still stands as its registration has
-- it: the organization has neither approved it nor changed its words by
-- the seat. The app of before revises and approves only while it does.
CREATE FUNCTION bot_seat_in_step(p_bot text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM registered_bots b
            JOIN bot_seat_requests q ON q.bot_grn = b.grn AND q.ended_at IS NULL AND q.began = 'member'
            JOIN bot_seats s ON s.grn = q.seat_grn AND s.version = b.soul_version
        WHERE b.grn = p_bot AND b.state = 'requested')
$$;

-- Gives a registration that is active or requested its seat, once.
CREATE FUNCTION bot_seat_of_registration(p_bot text) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
    v_bot  registered_bots;
    v_seat text := regexp_replace(p_bot, '/iam/bot/(reg-)?', '/iam/seat/');
    v_id   text;
BEGIN
    SELECT * INTO v_bot FROM registered_bots WHERE grn = p_bot AND state <> 'ended' AND seat_grn IS NULL;
    IF NOT FOUND THEN
        RETURN;
    END IF;
    INSERT INTO bot_seats (grn, org_grn, state, version, keeper_grn, instructions_shown, provisional,
                           bot_grn, accepted_version, filled_at, created_at)
    SELECT v_seat, v_bot.org_grn, a.state, v_bot.soul_version,
           (SELECT m.user_grn FROM org_members m
            WHERE m.org_grn = v_bot.org_grn AND m.role = 'owner'
            ORDER BY m.suspended_at IS NOT NULL, m.created_at, m.user_grn LIMIT 1),
           false, a.state = 'applied',
           CASE WHEN a.state = 'filled' THEN p_bot END,
           CASE WHEN a.state = 'filled' THEN v_bot.soul_version END,
           CASE WHEN a.state = 'filled' THEN coalesce(v_bot.decided_at, v_bot.created_at) END,
           v_bot.created_at
    FROM (SELECT CASE v_bot.state WHEN 'active' THEN 'filled' ELSE 'applied' END AS state) a;
    INSERT INTO bot_seat_terms (seat_grn, version, name, job, instructions, written_by, by_member, written_at)
    VALUES (v_seat, v_bot.soul_version, v_bot.name, '', v_bot.soul, v_bot.owner_grn, true, v_bot.created_at);
    INSERT INTO bot_seat_teams (seat_grn, group_grn)
    SELECT v_seat, g.grn FROM group_members m JOIN groups g ON g.grn = m.group_grn
    WHERE m.member_grn = p_bot AND g.org_grn = v_bot.org_grn;
    IF v_bot.state = 'requested' THEN
        INSERT INTO bot_seat_requests (seat_grn, began, member_grn, version, bot_grn, made_at)
        VALUES (v_seat, 'member', v_bot.owner_grn, v_bot.soul_version, p_bot, v_bot.created_at)
        RETURNING id INTO v_id;
    END IF;
    INSERT INTO bot_seat_moves (seat_grn, org_grn, what, by_grn, version, request_id, bot_grn, at)
    VALUES (v_seat, v_bot.org_grn, CASE v_bot.state WHEN 'active' THEN 'accepted' ELSE 'applied' END,
            v_bot.owner_grn, v_bot.soul_version, v_id, p_bot, coalesce(v_bot.decided_at, v_bot.created_at));
    UPDATE registered_bots SET seat_grn = v_seat WHERE grn = p_bot;
END
$$;

-- What becomes of a seat whose live request is over: it is open, or
-- goes where an application made it.
CREATE FUNCTION bot_seat_let_go(p_seat text) RETURNS void
LANGUAGE sql VOLATILE AS $$
    DELETE FROM bot_seats WHERE grn = p_seat AND provisional;
    UPDATE bot_seats SET state = 'open' WHERE grn = p_seat AND state IN ('asked', 'applied');
$$;

-- An introduction is the seat's, and stays when its bot goes.
CREATE OR REPLACE FUNCTION contact_intro_clear() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'org_members' THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.user_grn;
    ELSIF TG_TABLE_NAME IN ('groups', 'bot_seats') THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.grn;
    ELSIF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
        DELETE FROM contact_intros
        WHERE org_grn = 'grn:root/iam/org/' || grn_org(OLD.instance_grn)
          AND entry_grn = 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id
          AND bot_is(entry_grn, 'declared');
    END IF;
    RETURN NULL;
END
$$;
DROP TRIGGER contact_intro_clear_registration ON registered_bots;
CREATE TRIGGER contact_intro_clear_seat AFTER DELETE ON bot_seats
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();

-- Keeps the seat in step with a registration that is written without
-- it: by the operations of before, on this server or one it replaces,
-- and by a member's leaving. A step on a seat writes the seat first, so
-- there is nothing left to do here. The functions hold no EXCEPTION
-- block, as registered_bot_memberships_end (000139) says.
CREATE FUNCTION bot_seat_follow() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_seat bot_seats;
    v_req  bot_seat_requests;
    v_what text;
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO bot_memory_owners (bot_grn, org_grn, owner_grn) VALUES (NEW.grn, NEW.org_grn, NEW.owner_grn);
        PERFORM bot_seat_of_registration(NEW.grn);
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' OR NEW.state = 'ended' THEN
        IF NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
            RETURN NULL;
        END IF;
        v_what := 'removed';
        IF NOT EXISTS (SELECT 1 FROM org_members WHERE org_grn = OLD.org_grn AND user_grn = OLD.owner_grn) THEN
            v_what := 'left';
        END IF;
        DELETE FROM registered_bot_credentials WHERE bot_grn = OLD.grn;
        SELECT * INTO v_seat FROM bot_seats WHERE bot_grn = OLD.grn FOR UPDATE;
        IF FOUND THEN
            UPDATE bot_seats SET state = 'open', bot_grn = NULL, accepted_version = NULL, declined_version = NULL,
                pc_id = NULL, pc_name = NULL, filled_at = NULL
            WHERE grn = v_seat.grn;
            INSERT INTO bot_seat_moves (seat_grn, org_grn, what, version, bot_grn)
            VALUES (v_seat.grn, OLD.org_grn, v_what, v_seat.accepted_version, OLD.grn);
        END IF;
        SELECT * INTO v_req FROM bot_seat_requests WHERE bot_grn = OLD.grn AND ended_at IS NULL;
        IF FOUND THEN
            UPDATE bot_seat_requests SET ended_at = now(), ended_as = CASE v_what WHEN 'left' THEN 'left' ELSE 'ended' END
            WHERE id = v_req.id;
            INSERT INTO bot_seat_moves (seat_grn, org_grn, what, version, request_id, bot_grn)
            VALUES (v_req.seat_grn, OLD.org_grn, v_what, v_req.version, v_req.id, OLD.grn);
            PERFORM bot_seat_let_go(v_req.seat_grn);
        END IF;
        RETURN NULL;
    END IF;

    -- An application of before, revised or approved by the operations of
    -- before.
    SELECT * INTO v_req FROM bot_seat_requests WHERE bot_grn = NEW.grn AND ended_at IS NULL;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    SELECT * INTO v_seat FROM bot_seats WHERE grn = v_req.seat_grn FOR UPDATE;
    IF v_req.began <> 'member' OR v_seat.version <> OLD.soul_version THEN
        RAISE EXCEPTION 'the application is answered by its seat now';
    END IF;
    IF NEW.state = 'active' THEN
        UPDATE bot_seat_requests SET ended_at = now(), ended_as = 'accepted' WHERE id = v_req.id;
        UPDATE bot_seats SET state = 'filled', provisional = false, bot_grn = NEW.grn,
            accepted_version = version, filled_at = now()
        WHERE grn = v_seat.grn;
        v_what := 'approved';
    ELSE
        INSERT INTO bot_seat_terms (seat_grn, version, name, job, instructions, written_by, by_member)
        SELECT v_seat.grn, NEW.soul_version, NEW.name, t.job, NEW.soul, NEW.owner_grn, true
        FROM bot_seat_terms t WHERE t.seat_grn = v_seat.grn AND t.version = v_seat.version;
        UPDATE bot_seats SET version = NEW.soul_version WHERE grn = v_seat.grn;
        UPDATE bot_seat_requests SET version = NEW.soul_version WHERE id = v_req.id;
        v_what := 'terms_changed';
    END IF;
    INSERT INTO bot_seat_moves (seat_grn, org_grn, what, version, request_id, bot_grn)
    VALUES (v_seat.grn, NEW.org_grn, v_what, NEW.soul_version, v_req.id, NEW.grn);
    RETURN NULL;
END
$$;

SELECT bot_seat_of_registration(grn) FROM registered_bots WHERE state <> 'ended';
-- One that ended before has no seat, and is known by the address it had.
UPDATE registered_bots SET seat_grn = regexp_replace(grn, '/iam/bot/(reg-)?', '/iam/seat/') WHERE state = 'ended';

CREATE TRIGGER bot_seat_follow_made AFTER INSERT ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_seat_follow();
CREATE TRIGGER bot_seat_follow_changed AFTER UPDATE OF state, soul_version ON registered_bots
    FOR EACH ROW
    WHEN (NEW.state IS DISTINCT FROM OLD.state OR (NEW.state = 'requested' AND NEW.soul_version <> OLD.soul_version))
    EXECUTE FUNCTION bot_seat_follow();
CREATE TRIGGER bot_seat_follow_deleted AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_seat_follow();

-- A member who leaves ends their registrations and what is asked of
-- them or by them, and their seats open. Who is a member again answers
-- for their ended ones again, so the policy service is told both times.
CREATE FUNCTION bot_seats_of_member() RETURNS trigger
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
CREATE TRIGGER bot_seats_of_member AFTER INSERT OR DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION bot_seats_of_member();

-- A seat's address leads to its bot by the bot's row, and no more by the
-- identifier of the one that came first (ADR-0394 decision 14).
CREATE INDEX registered_bots_seat_idx ON registered_bots (seat_grn) WHERE state = 'active';
CREATE OR REPLACE FUNCTION team_contact_receives(p_group text, p_contact text) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM groups g
            JOIN group_members gm ON gm.group_grn = g.grn
            JOIN org_members m ON m.org_grn = g.org_grn AND m.user_grn = gm.member_grn
        WHERE g.grn = p_group AND gm.member_grn = p_contact AND m.suspended_at IS NULL
    ) OR EXISTS (
        SELECT 1 FROM groups g
            JOIN group_members gm ON gm.group_grn = g.grn
            JOIN placed_bots p ON p.org_grn = g.org_grn AND p.grn = gm.member_grn
        WHERE g.grn = p_group AND gm.member_grn = p_contact AND p.id = grn_id(p_contact)
          AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = p_contact)
    ) OR EXISTS (
        SELECT 1 FROM groups g
            JOIN registered_bots b ON b.org_grn = g.org_grn
            JOIN org_members m ON m.org_grn = b.org_grn AND m.user_grn = b.owner_grn
            JOIN group_members gb ON gb.group_grn = g.grn AND gb.member_grn = b.grn
            JOIN group_members go ON go.group_grn = g.grn AND go.member_grn = b.owner_grn
        WHERE g.grn = p_group AND b.seat_grn = p_contact
          AND b.state = 'active' AND m.suspended_at IS NULL
          AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = b.grn)
    )
$$;

CREATE OR REPLACE VIEW team_mail_read AS
SELECT m.id, m.org_grn, m.team_grn, coalesce(g.name, m.team_name)::text AS team_name, m.direction,
       coalesce(m.writer_grn, '')::text AS writer_grn,
       coalesce(wu.nickname, '')::text AS writer_person_name,
       coalesce(wb.name, wp.name, '')::text AS writer_bot_name,
       coalesce(wm.user_grn, wb.owner_grn, wp.org_grn, '')::text AS writer_owner,
       m.by_garam, coalesce(m.for_grn, '')::text AS for_grn, coalesce(m.in_reply_to, '')::text AS in_reply_to, m.created_at,
       coalesce(m.received, '')::text AS received,
       coalesce(m.via_grn, '')::text AS via_grn, coalesce(m.via_contact, '')::text AS via_contact,
       (m.via_grn IS NOT NULL AND team_contact_receives(m.via_grn, m.via_contact))::boolean AS via_receives,
       coalesce(vb.owner_grn, '')::text AS via_owner,
       coalesce(m.holder_grn, '')::text AS holder_grn, coalesce(hu.nickname, '')::text AS holder_person_name,
       coalesce(hb.name, hp.name, '')::text AS holder_bot_name,
       m.held_at, m.answered_at, m.taken_at,
       coalesce(ws.seat_grn, '')::text AS writer_seat, coalesce(vb.grn, '')::text AS via_bot, coalesce(hb.grn, '')::text AS holder_bot
FROM team_mail m
    LEFT JOIN groups g ON g.grn = m.team_grn
    LEFT JOIN org_members wm ON wm.org_grn = m.org_grn AND wm.user_grn = m.writer_grn
    LEFT JOIN users wu ON wu.grn = m.writer_grn
    LEFT JOIN registered_bots wb ON wb.org_grn = m.org_grn AND wb.grn = m.writer_grn AND wb.state = 'active'
    LEFT JOIN registered_bots ws ON ws.org_grn = m.org_grn AND ws.grn = m.writer_grn
    LEFT JOIN placed_bots wp ON wp.org_grn = m.org_grn AND wp.grn = m.writer_grn AND wp.id = grn_id(m.writer_grn)
    LEFT JOIN registered_bots vb ON vb.org_grn = m.org_grn AND vb.seat_grn = m.via_contact AND vb.state = 'active'
    LEFT JOIN users hu ON hu.grn = m.holder_grn
    LEFT JOIN registered_bots hb ON hb.org_grn = m.org_grn AND hb.seat_grn = m.holder_grn AND hb.state = 'active'
    LEFT JOIN placed_bots hp ON hp.org_grn = m.org_grn AND hp.grn = m.holder_grn AND hp.id = grn_id(m.holder_grn);

-- What a seat holds and received for a team is the seat's, and stays
-- for its next bot.
CREATE OR REPLACE FUNCTION team_mail_clear_row() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_bot text;
BEGIN
    IF TG_TABLE_NAME = 'bot_declarations' THEN
        IF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
            v_bot := 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id;
            IF bot_is(v_bot, 'declared') THEN
                PERFORM team_mail_clear(v_bot);
            END IF;
        END IF;
    ELSE
        PERFORM team_mail_clear(OLD.grn);
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER team_mail_clear_seat AFTER DELETE ON bot_seats
    FOR EACH ROW EXECUTE FUNCTION team_mail_clear_row();

-- Putting the bot in a seat in a team, or taking it out, does the same
-- to the seat. Changing the seat's teams changes the seat's alone.
CREATE FUNCTION bot_seat_teams_follow() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        WITH put AS (
            INSERT INTO bot_seat_teams (seat_grn, group_grn)
            SELECT s.grn, NEW.group_grn FROM bot_seats s WHERE s.bot_grn = NEW.member_grn
            ON CONFLICT DO NOTHING
            RETURNING seat_grn
        )
        INSERT INTO bot_seat_moves (seat_grn, org_grn, what, about_grn, bot_grn)
        SELECT s.grn, s.org_grn, 'team_added', NEW.group_grn, s.bot_grn FROM put JOIN bot_seats s ON s.grn = put.seat_grn;
    ELSE
        WITH taken AS (
            DELETE FROM bot_seat_teams t USING bot_seats s
            WHERE s.bot_grn = OLD.member_grn AND t.seat_grn = s.grn AND t.group_grn = OLD.group_grn
            RETURNING s.grn, s.org_grn, s.bot_grn
        )
        INSERT INTO bot_seat_moves (seat_grn, org_grn, what, about_grn, bot_grn)
        SELECT t.grn, t.org_grn, 'team_removed', OLD.group_grn, t.bot_grn
        FROM taken t JOIN orgs o ON o.grn = t.org_grn;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_seat_teams_follow AFTER INSERT OR DELETE ON group_members
    FOR EACH ROW EXECUTE FUNCTION bot_seat_teams_follow();
