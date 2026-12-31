-- The addresses of bots' email and who reads it (ADR-0476 decisions 11,
-- 12, 20 and 22; ADR-0477 decision 5).
--
-- What this adds:
--   email_org_states: the value an organization's digests are keyed by,
--       drawn once and sealed.
--   email_addresses: one row an address an organization gave. The address
--       is sealed, and found by a keyed digest of it.
--   email_address_holders: which bot had an address, from when and until
--       when. The row stays when the bot goes.
--   email_settings: whether a bot's email is on, and its value.
--   email_readers: the people and teams who read it beside the person who
--       answers for the bot.
--   bot_answerers: who answers for a bot, where no active registration
--       says.
--
-- The foreign key to cowork_space_keys keeps the version a row is sealed
-- under.
--
-- An organization's name can be taken again after it is deleted, and a
-- row of email_domains outlives its organization. org_gone says that a
-- row is of a former one, so that the present one does not read it.
--
-- What this does to stored rows: a row of email_domains whose
-- organization is not there, or was made after the row, is marked.
SET LOCAL lock_timeout = '5s';

ALTER TABLE email_domains ADD COLUMN org_gone boolean NOT NULL DEFAULT false;
UPDATE email_domains d SET org_gone = true
WHERE NOT EXISTS (SELECT 1 FROM orgs o WHERE o.grn = d.org_grn AND o.created_at <= d.created_at);

CREATE OR REPLACE FUNCTION email_domains_end_with_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE email_domains SET org_gone = true, state = 'ended',
        changes = CASE WHEN state = 'ended' THEN changes
            ELSE changes || jsonb_build_array(jsonb_build_object('state', 'ended', 'at', now())) END
    WHERE org_grn = OLD.grn AND NOT org_gone;
    RETURN OLD;
END $$;

CREATE TABLE email_org_states (
    org_grn           text PRIMARY KEY REFERENCES orgs (grn) ON DELETE CASCADE,
    digest_key_sealed bytea NOT NULL,
    key_version       integer NOT NULL CHECK (key_version >= 1),
    CONSTRAINT email_org_states_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT email_org_states_sealed_check CHECK (
        octet_length(digest_key_sealed) >= 33 AND substring(digest_key_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX email_org_states_of_org ON email_org_states (org_grn, key_version);

CREATE TABLE email_addresses (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    domain_id   uuid NOT NULL REFERENCES email_domains (id),
    kind        text NOT NULL CHECK (kind IN ('own', 'forwarded', 'forwarding')),
    name_sealed bytea NOT NULL,
    name_digest bytea NOT NULL CHECK (octet_length(name_digest) = 32),
    key_version integer NOT NULL CHECK (key_version >= 1),
    created_at  timestamptz NOT NULL,
    UNIQUE (org_grn, name_digest),
    CONSTRAINT email_addresses_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT email_addresses_sealed_check CHECK (
        octet_length(name_sealed) >= 33 AND substring(name_sealed FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX email_addresses_of_org ON email_addresses (org_grn, key_version);

CREATE TABLE email_address_holders (
    address_id uuid NOT NULL REFERENCES email_addresses (id) ON DELETE CASCADE,
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    held_from  timestamptz NOT NULL,
    held_until timestamptz,
    PRIMARY KEY (address_id, held_from)
);
CREATE UNIQUE INDEX email_address_held_by_one ON email_address_holders (address_id) WHERE held_until IS NULL;
CREATE INDEX email_address_holders_of_bot ON email_address_holders (org_grn, bot_grn);

CREATE TABLE email_settings (
    org_grn text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn text NOT NULL,
    enabled boolean NOT NULL,
    value   text NOT NULL CHECK (value IN ('allow', 'ask')),
    version bigint NOT NULL CHECK (version >= 1),
    PRIMARY KEY (org_grn, bot_grn)
);

CREATE TABLE email_readers (
    org_grn    text NOT NULL,
    bot_grn    text NOT NULL,
    reader_grn text NOT NULL,
    PRIMARY KEY (org_grn, bot_grn, reader_grn),
    FOREIGN KEY (org_grn, bot_grn) REFERENCES email_settings (org_grn, bot_grn) ON DELETE CASCADE
);
CREATE INDEX email_readers_who ON email_readers (reader_grn);

CREATE TABLE bot_answerers (
    org_grn    text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn    text NOT NULL,
    person_grn text NOT NULL,
    PRIMARY KEY (org_grn, bot_grn)
);
CREATE INDEX bot_answerers_who ON bot_answerers (person_grn);

-- Each of these runs in the transaction of the statement that ends what a
-- row named, whichever path wrote it.

-- A member who leaves, is suspended or whose account is erased answers for
-- no bot of the organization and reads no email of it. The email stays.
CREATE FUNCTION member_answers_no_more() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM bot_answerers WHERE org_grn = OLD.org_grn AND person_grn = OLD.user_grn;
    DELETE FROM email_readers WHERE org_grn = OLD.org_grn AND reader_grn = OLD.user_grn;
    RETURN NULL;
END $$;

CREATE TRIGGER member_answers_no_more_left AFTER DELETE ON org_members
    FOR EACH ROW EXECUTE FUNCTION member_answers_no_more();
CREATE TRIGGER member_answers_no_more_suspended AFTER UPDATE OF suspended_at ON org_members
    FOR EACH ROW WHEN (OLD.suspended_at IS NULL AND NEW.suspended_at IS NOT NULL)
    EXECUTE FUNCTION member_answers_no_more();

CREATE FUNCTION team_reads_no_more() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM email_readers WHERE org_grn = OLD.org_grn AND reader_grn = OLD.grn;
    RETURN NULL;
END $$;

CREATE TRIGGER team_reads_no_more AFTER DELETE ON groups
    FOR EACH ROW EXECUTE FUNCTION team_reads_no_more();

-- Email left behind by an ended registration has nobody responsible and no
-- reader. A registration is deleted with its owner's account, so a
-- deletion ends it too.
CREATE FUNCTION ended_registration_answers_no_more() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM bot_answerers WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    DELETE FROM email_readers WHERE org_grn = OLD.org_grn AND bot_grn = OLD.grn;
    RETURN NULL;
END $$;

CREATE TRIGGER ended_registration_answers_no_more AFTER UPDATE OF state ON registered_bots
    FOR EACH ROW WHEN (OLD.state <> 'ended' AND NEW.state = 'ended')
    EXECUTE FUNCTION ended_registration_answers_no_more();
CREATE TRIGGER removed_registration_answers_no_more AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION ended_registration_answers_no_more();

-- An organization that connects a name again, to receive, gives its
-- addresses the new domain row.
CREATE FUNCTION addresses_follow_their_domain() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE email_addresses SET domain_id = NEW.id
    WHERE org_grn = NEW.org_grn
      AND domain_id IN (SELECT id FROM email_domains WHERE org_grn = NEW.org_grn AND name = NEW.name AND state = 'ended');
    RETURN NULL;
END $$;

CREATE TRIGGER addresses_follow_their_domain AFTER INSERT ON email_domains
    FOR EACH ROW WHEN (NEW.receives) EXECUTE FUNCTION addresses_follow_their_domain();
