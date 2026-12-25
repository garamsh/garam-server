-- What the next bot of a seat may be given, and the mail that waits for
-- it (ADR-0393 decisions 5, 8 and 9).
--
-- What this does to stored rows: nothing. A seat's list begins with
-- what its bot has when it leaves from now on.
SET LOCAL lock_timeout = '5s';

-- The list, which gives nothing. `from_bot` is what the last bot had,
-- and goes with the next one's end, where it is not had again; the rest
-- an administrator added. `resource` is the GRN of a team, a project or
-- what a role is on, the identifier of a page, and the name of an app
-- connection or of a policy; `role` that of a role and of a page.
CREATE TABLE bot_seat_rights (
    id       text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    seat_grn text NOT NULL REFERENCES bot_seats (grn) ON DELETE CASCADE,
    kind     text NOT NULL CHECK (kind IN ('team', 'project', 'role', 'page', 'app_connection', 'policy')),
    resource text NOT NULL,
    role     text NOT NULL DEFAULT '' CHECK ((role <> '') = (kind IN ('role', 'page'))),
    from_bot boolean NOT NULL,
    UNIQUE (seat_grn, kind, resource, role)
);

-- What was confirmed with a request, by whoever asked or approved
-- (bot_seat_requests.by_grn), and whether the acceptance left it out.
-- It is what was confirmed and no reference, since the list changes.
CREATE TABLE bot_seat_request_rights (
    request_id text NOT NULL REFERENCES bot_seat_requests (id) ON DELETE CASCADE,
    right_id   text NOT NULL,
    kind       text NOT NULL,
    resource   text NOT NULL,
    role       text NOT NULL,
    left_out   boolean NOT NULL DEFAULT false,
    PRIMARY KEY (request_id, right_id)
);

-- The roles an acceptance gave that the policy service is still to be
-- told, each as a policy of whoever confirmed it, `policy_id`. A row
-- goes once the service has stored the policy or refused its writer.
CREATE TABLE bot_seat_roles (
    policy_id    text PRIMARY KEY,
    request_id   text NOT NULL,
    right_id     text NOT NULL,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn      text NOT NULL REFERENCES registered_bots (grn) ON DELETE CASCADE,
    resource     text NOT NULL,
    role         text NOT NULL,
    by_grn       text NOT NULL,
    made_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (request_id, right_id) REFERENCES bot_seat_request_rights (request_id, right_id) ON DELETE CASCADE
);
CREATE INDEX bot_seat_roles_bot_idx ON bot_seat_roles (bot_grn);
CREATE INDEX bot_seat_roles_org_idx ON bot_seat_roles (org_grn);
CREATE INDEX bot_seat_roles_right_idx ON bot_seat_roles (request_id, right_id);

-- The bot that left the seat last, while the policy service has not
-- been asked yet which roles and policies name it. The database cannot
-- ask when the bot leaves.
ALTER TABLE bot_seats ADD COLUMN unread_bot text;

-- Mail written to a seat with no bot in it. It becomes the next bot's
-- when one comes, and nobody but its writer reads it until then.
CREATE TABLE bot_seat_mail (
    id           text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    seat_grn     text NOT NULL REFERENCES bot_seats (grn) ON DELETE CASCADE,
    person_grn   text REFERENCES users (grn) ON DELETE CASCADE,
    from_bot_grn text,
    body         text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 65536),
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((person_grn IS NULL) <> (from_bot_grn IS NULL))
);
CREATE INDEX bot_seat_mail_seat_idx ON bot_seat_mail (seat_grn, created_at);
CREATE INDEX bot_seat_mail_person_idx ON bot_seat_mail (person_grn) WHERE person_grn IS NOT NULL;
CREATE INDEX bot_seat_mail_bot_idx ON bot_seat_mail (from_bot_grn) WHERE from_bot_grn IS NOT NULL;

-- What waited is the bot's that comes, whichever operation puts it in
-- the seat, with the time it was written.
CREATE FUNCTION bot_seat_mail_give() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    WITH taken AS (DELETE FROM bot_seat_mail WHERE seat_grn = NEW.grn RETURNING *)
    INSERT INTO registered_bot_mail (id, bot_grn, person_grn, from_bot_grn, direction, body, created_at)
    SELECT t.id, NEW.bot_grn, t.person_grn, t.from_bot_grn, 'in', t.body, t.created_at FROM taken t;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_seat_mail_give AFTER UPDATE OF bot_grn ON bot_seats
    FOR EACH ROW WHEN (OLD.bot_grn IS NULL AND NEW.bot_grn IS NOT NULL) EXECUTE FUNCTION bot_seat_mail_give();

-- Writes what a bot has to its seat's list as its registration ends,
-- before the triggers that take it. The organization's lock is held by
-- whatever ends one. Shares of a task's page alone are the task's.
CREATE FUNCTION bot_seat_rights_keep() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM bot_seats s JOIN orgs o ON o.grn = s.org_grn WHERE s.grn = OLD.seat_grn) THEN
        WITH had AS (
            SELECT 'team' AS kind, m.group_grn AS resource, '' AS role FROM group_members m WHERE m.member_grn = OLD.grn
            UNION ALL
            SELECT 'project', m.project_grn, '' FROM project_members m WHERE m.member_grn = OLD.grn
            UNION ALL
            SELECT 'page', s.node_id::text, s.role FROM cowork_shares s JOIN cowork_nodes n ON n.id = s.node_id
            WHERE s.recipient_grn = OLD.grn AND NOT s.page_only AND n.org_grn = OLD.org_grn
            UNION ALL
            SELECT 'app_connection', c.name, '' FROM connection_allowed_bots c WHERE c.org_grn = OLD.org_grn AND c.bot_grn = OLD.grn
        ), gone AS (
            DELETE FROM bot_seat_rights r
            WHERE r.seat_grn = OLD.seat_grn AND r.from_bot
              AND NOT EXISTS (SELECT 1 FROM had h WHERE (h.kind, h.resource, h.role) = (r.kind, r.resource, r.role))
        )
        INSERT INTO bot_seat_rights (seat_grn, kind, resource, role, from_bot)
        SELECT OLD.seat_grn, h.kind, h.resource, h.role, true FROM had h
        ON CONFLICT (seat_grn, kind, resource, role) DO NOTHING;
        UPDATE bot_seats SET unread_bot = OLD.grn WHERE grn = OLD.seat_grn;
    END IF;
    DELETE FROM connection_allowed_bots WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    DELETE FROM bot_seat_roles WHERE bot_grn = OLD.grn;
    RETURN CASE TG_OP WHEN 'DELETE' THEN OLD ELSE NEW END;
END
$$;
CREATE TRIGGER bot_seat_rights_keep BEFORE UPDATE OF state ON registered_bots
    FOR EACH ROW WHEN (OLD.state = 'active' AND NEW.state = 'ended') EXECUTE FUNCTION bot_seat_rights_keep();
CREATE TRIGGER bot_seat_rights_keep_deleted BEFORE DELETE ON registered_bots
    FOR EACH ROW WHEN (OLD.state = 'active') EXECUTE FUNCTION bot_seat_rights_keep();

-- A seat's address holds the mail garam writes in its name, so it is of
-- its organization, and stays so once the seat is deleted.
CREATE OR REPLACE FUNCTION bot_mail_org(bot text) RETURNS text
LANGUAGE sql STABLE STRICT AS $$
    SELECT b.org_grn FROM registered_bots b WHERE b.grn = bot AND b.state = 'active'
    UNION ALL
    SELECT p.org_grn FROM placed_bots p
    WHERE grn_type(bot) = 'bot' AND p.id = grn_id(bot) AND p.grn = bot
    UNION ALL
    SELECT m.org_grn FROM bot_seat_moves m WHERE grn_type(bot) = 'seat' AND m.seat_grn = bot
    LIMIT 1
$$;

-- Tells who wrote what waits at a seat that is deleted that it came to
-- nobody, with how it began. For a member's bot its owner is told, while
-- they are a member and not suspended, and for one the organization runs
-- nobody is: no bot has mail from a seat's address, which no desktop of
-- before the seats can read and nobody would read an answer to.
CREATE FUNCTION bot_seat_mail_undelivered() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_body constant text := 'What was written to this seat was not delivered: the seat was deleted while no bot was in it. '
        'Write to somebody else in the organization if it still needs an answer.' || E'\n\nIt began: ';
BEGIN
    IF EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, m.person_grn, 'out', v_body || left(m.body, 200) FROM bot_seat_mail m
        WHERE m.seat_grn = OLD.grn AND m.person_grn IS NOT NULL
        ORDER BY m.created_at;
        INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
        SELECT OLD.grn, o.user_grn, 'out', 'Your bot "' || b.name || '" wrote to this seat. ' || v_body || left(m.body, 200)
        FROM bot_seat_mail m
            JOIN registered_bots b ON b.grn = m.from_bot_grn AND b.org_grn = OLD.org_grn
            JOIN org_members o ON o.org_grn = b.org_grn AND o.user_grn = b.owner_grn AND o.suspended_at IS NULL
        WHERE m.seat_grn = OLD.grn
        ORDER BY m.created_at;
    END IF;
    RETURN OLD;
END
$$;
CREATE TRIGGER bot_seat_mail_undelivered BEFORE DELETE ON bot_seats
    FOR EACH ROW EXECUTE FUNCTION bot_seat_mail_undelivered();

-- What garam wrote in a seat's name goes with the organization.
CREATE FUNCTION bot_seat_mail_clear() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM registered_bot_mail WHERE bot_grn = OLD.seat_grn;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_seat_mail_clear AFTER DELETE ON bot_seat_moves
    FOR EACH ROW EXECUTE FUNCTION bot_seat_mail_clear();
