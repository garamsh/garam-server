-- The mail of teams (ADR-0394 decision 9, ADR-0412 decision 2). A row
-- is one piece written to a team, `in`, or one answer in its name,
-- `out`. Members and bots are named by address, a member's bot by its
-- seat's where somebody holds or receives and by its own GRN where one
-- wrote or is written to.
SET LOCAL lock_timeout = '5s';
CREATE TABLE team_mail (
    id          text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    -- Not a key: what a team answered is read after it is deleted, under
    -- the name it had.
    team_grn    text NOT NULL,
    team_name   text NOT NULL,
    direction   text NOT NULL CHECK (direction IN ('in', 'out')),
    -- Null in an answer of garam's, and in one whose writer's account was
    -- deleted.
    writer_grn  text,
    by_garam    boolean NOT NULL DEFAULT false,
    for_grn     text,
    body        text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 65536),
    in_reply_to text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- Who received a piece when it was stored: the team's own contact,
    -- the one of a team above, whom via_grn and via_contact name, or the
    -- organization's owners and administrators. via_contact is cleared
    -- with the account or the bot it names.
    received    text CHECK (received IN ('team', 'above', 'admins')),
    via_grn     text,
    via_contact text,
    holder_grn  text,
    held_at     timestamptz,
    answered_at timestamptz,
    -- When the bot an answer is for took it.
    taken_at    timestamptz,
    CHECK ((direction = 'in') = (received IS NOT NULL)),
    CHECK ((direction = 'out') = (for_grn IS NOT NULL)),
    CHECK (direction = 'out' OR writer_grn IS NOT NULL),
    CHECK (direction = 'in' OR in_reply_to IS NOT NULL),
    CHECK ((holder_grn IS NULL) = (held_at IS NULL)),
    CHECK ((received IS NOT DISTINCT FROM 'above') = (via_grn IS NOT NULL)),
    CHECK (via_contact IS NULL OR via_grn IS NOT NULL)
);
CREATE INDEX team_mail_waiting_idx ON team_mail (org_grn, created_at, id) WHERE direction = 'in' AND answered_at IS NULL;
CREATE INDEX team_mail_team_waiting_idx ON team_mail (team_grn, writer_grn) WHERE direction = 'in' AND answered_at IS NULL;
CREATE INDEX team_mail_for_idx ON team_mail (for_grn, created_at, id) WHERE direction = 'out';
CREATE INDEX team_mail_writer_idx ON team_mail (writer_grn);
CREATE INDEX team_mail_holder_idx ON team_mail (holder_grn) WHERE holder_grn IS NOT NULL;
CREATE INDEX team_mail_via_idx ON team_mail (via_contact) WHERE via_contact IS NOT NULL;
-- One piece has one answer.
CREATE UNIQUE INDEX team_mail_answer_idx ON team_mail (in_reply_to) WHERE direction = 'out';

-- What an account or a bot wrote, and what was answered it, goes with
-- it, as its other mail does. What it answered for a team stays with
-- whom it was for.
CREATE FUNCTION team_mail_clear(p_who text) RETURNS void
LANGUAGE sql VOLATILE AS $$
    DELETE FROM team_mail WHERE writer_grn = p_who AND direction = 'in';
    DELETE FROM team_mail WHERE for_grn = p_who AND direction = 'out';
    UPDATE team_mail SET writer_grn = NULL WHERE writer_grn = p_who;
    UPDATE team_mail SET holder_grn = NULL, held_at = NULL WHERE holder_grn = p_who;
    UPDATE team_mail SET via_contact = NULL WHERE via_contact = p_who;
$$;
CREATE FUNCTION team_mail_clear_row() RETURNS trigger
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
        IF TG_TABLE_NAME = 'registered_bots' THEN
            -- It held and received by its seat's address.
            PERFORM team_mail_clear(replace(OLD.grn, '/iam/bot/reg-', '/iam/seat/'));
        END IF;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER team_mail_clear_user AFTER DELETE ON users
    FOR EACH ROW EXECUTE FUNCTION team_mail_clear_row();
CREATE TRIGGER team_mail_clear_registration AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION team_mail_clear_row();
CREATE TRIGGER team_mail_clear_declaration AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION team_mail_clear_row();

-- A piece or an answer with what is read of whoever it names: who wrote
-- it, for whom a bot that wrote it acts, which is empty where it is no
-- member or bot of the organization any more, and whether the contact
-- above who received it can still, for whom that one acts. It has no
-- body: a list reads those of what it shows alone.
CREATE VIEW team_mail_read AS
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
       m.held_at, m.answered_at, m.taken_at
FROM team_mail m
    LEFT JOIN groups g ON g.grn = m.team_grn
    LEFT JOIN org_members wm ON wm.org_grn = m.org_grn AND wm.user_grn = m.writer_grn
    LEFT JOIN users wu ON wu.grn = m.writer_grn
    LEFT JOIN registered_bots wb ON wb.org_grn = m.org_grn AND wb.grn = m.writer_grn AND wb.state = 'active'
    LEFT JOIN placed_bots wp ON wp.org_grn = m.org_grn AND wp.grn = m.writer_grn AND wp.id = grn_id(m.writer_grn)
    LEFT JOIN registered_bots vb ON vb.org_grn = m.org_grn AND m.via_contact LIKE 'grn:%/iam/seat/%'
        AND vb.grn = replace(m.via_contact, '/iam/seat/', '/iam/bot/reg-')
    LEFT JOIN users hu ON hu.grn = m.holder_grn
    LEFT JOIN registered_bots hb ON hb.org_grn = m.org_grn AND m.holder_grn LIKE 'grn:%/iam/seat/%'
        AND hb.grn = replace(m.holder_grn, '/iam/seat/', '/iam/bot/reg-')
    LEFT JOIN placed_bots hp ON hp.org_grn = m.org_grn AND hp.grn = m.holder_grn AND hp.id = grn_id(m.holder_grn);
