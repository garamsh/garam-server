-- A bot mails another bot of its organization, and a bot declared on a
-- cluster holds mail as a registered one does (ADR-0388).
--
-- The mail a bot wrote names it in from_bot_grn and no person. A bot of
-- either kind may hold or write mail, so bot_grn no longer references
-- registered_bots: the triggers below end a bot's mail with the bot.

-- bot_mail_org answers the organization of a bot that may hold and
-- write mail now: an active registration, or a live declaration on one
-- of the organization's instances. It answers nothing for any other.
CREATE FUNCTION bot_mail_org(bot text) RETURNS text
LANGUAGE sql STABLE STRICT AS $$
    SELECT b.org_grn FROM registered_bots b WHERE b.grn = bot AND b.state = 'active'
    UNION ALL
    SELECT i.org_grn FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
    WHERE grn_type(bot) = 'bot' AND d.id = grn_id(bot) AND d.kind = 'Bot' AND NOT d.tombstoned
      AND grn_org(bot) = grn_id(i.org_grn)
    LIMIT 1
$$;

ALTER TABLE registered_bot_mail
    DROP CONSTRAINT registered_bot_mail_bot_grn_fkey,
    ALTER COLUMN person_grn DROP NOT NULL,
    ADD COLUMN from_bot_grn text,
    ADD CONSTRAINT registered_bot_mail_one_writer CHECK ((person_grn IS NULL) <> (from_bot_grn IS NULL)),
    ADD CONSTRAINT registered_bot_mail_bot_writes_in CHECK (from_bot_grn IS NULL OR direction = 'in');

CREATE INDEX registered_bot_mail_from_bot_idx ON registered_bot_mail (from_bot_grn)
    WHERE from_bot_grn IS NOT NULL;

-- An answer to a bot is mail for it, so the one answer a piece of mail
-- takes is counted whichever way it goes.
DROP INDEX registered_bot_mail_answer_idx;
CREATE UNIQUE INDEX registered_bot_mail_answer_idx ON registered_bot_mail (in_reply_to)
    WHERE in_reply_to IS NOT NULL;

CREATE FUNCTION bot_mail_clear_declaration() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row bot_declarations;
    v_bot text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        v_bot := 'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
        DELETE FROM registered_bot_mail WHERE bot_grn = v_bot OR from_bot_grn = v_bot;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_mail_clear_declaration
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_mail_clear_declaration();

CREATE FUNCTION bot_mail_clear_registration() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    DELETE FROM registered_bot_mail WHERE bot_grn = OLD.grn OR from_bot_grn = OLD.grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_mail_clear_registration
    AFTER DELETE ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_mail_clear_registration();
