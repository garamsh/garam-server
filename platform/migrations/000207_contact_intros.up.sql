-- What an entry of an organization's contacts does and when to write to
-- it, in one line somebody wrote (ADR-0394 decision 7). entry_grn is
-- its address: a person's, a declared bot's or a team's own GRN, and a
-- member's bot's seat.
SET LOCAL lock_timeout = '5s';
CREATE TABLE contact_intros (
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    entry_grn  text NOT NULL,
    about      text NOT NULL CHECK (char_length(about) BETWEEN 1 AND 200),
    written_by text NOT NULL,
    written_at timestamptz NOT NULL,
    PRIMARY KEY (org_grn, entry_grn)
);

-- An introduction goes with what it is of, so nobody who comes to be at
-- the address later is introduced by it.
CREATE FUNCTION contact_intro_clear() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'org_members' THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.user_grn;
    ELSIF TG_TABLE_NAME = 'groups' THEN
        DELETE FROM contact_intros WHERE org_grn = OLD.org_grn AND entry_grn = OLD.grn;
    ELSIF TG_TABLE_NAME = 'registered_bots' THEN
        IF TG_OP = 'DELETE' OR NEW.state = 'ended' THEN
            DELETE FROM contact_intros WHERE org_grn = OLD.org_grn
                AND entry_grn = replace(OLD.grn, '/iam/bot/reg-', '/iam/seat/');
        END IF;
    ELSIF OLD.kind = 'Bot' AND (TG_OP = 'DELETE' OR NEW.tombstoned) THEN
        DELETE FROM contact_intros
        WHERE org_grn = 'grn:root/iam/org/' || grn_org(OLD.instance_grn)
          AND entry_grn = 'grn:' || grn_org(OLD.instance_grn) || '/iam/bot/' || OLD.id
          AND bot_is(entry_grn, 'declared');
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER contact_intro_clear_member AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();
CREATE TRIGGER contact_intro_clear_group AFTER DELETE ON groups
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();
CREATE TRIGGER contact_intro_clear_registration AFTER DELETE OR UPDATE OF state ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();
CREATE TRIGGER contact_intro_clear_declaration AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION contact_intro_clear();

-- Who receives the mail of a team, by address, a member's bot by its
-- seat's (ADR-0394 decision 8). It stays while they cannot receive, so
-- nothing points it elsewhere on its own.
ALTER TABLE groups ADD COLUMN contact_grn text;

-- Whether whoever is at p_contact receives for the team p_group as
-- things are: a person in it who is not suspended, a declared bot in it
-- that is switched on, or a member's bot that is switched on and in it
-- together with its owner, who is not suspended. A member's bot is
-- named by its seat alone.
CREATE FUNCTION team_contact_receives(p_group text, p_contact text) RETURNS boolean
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
        WHERE g.grn = p_group AND p_contact LIKE 'grn:%/iam/seat/%'
          AND b.grn = replace(p_contact, '/iam/seat/', '/iam/bot/reg-')
          AND b.state = 'active' AND m.suspended_at IS NULL
          AND NOT EXISTS (SELECT 1 FROM bot_switch_offs s WHERE s.bot_grn = b.grn)
    )
$$;
