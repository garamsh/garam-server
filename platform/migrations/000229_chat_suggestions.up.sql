-- Whether a person stopped the suggestions of one of their chats
-- (ADR-0423). No suggestion itself is kept.
--
-- A lock that is not had in 5 seconds is given up, so that nobody
-- queues behind the wait.
SET LOCAL lock_timeout = '5s';

ALTER TABLE org_chat_settings ADD COLUMN suggest_off boolean NOT NULL DEFAULT false;

-- A person's settings of a chat with a bot go when the bot does, however
-- it goes: a declaration tombstoned or deleted, a registration ended or
-- deleted, a personal bot deleted. A deleted account takes its own
-- settings with it elsewhere.
CREATE FUNCTION chat_settings_of_declaration_end() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM org_chat_settings WHERE conversation =
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER chat_settings_of_declaration_end
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION chat_settings_of_declaration_end();

CREATE FUNCTION chat_settings_of_registration_end() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM org_chat_settings WHERE conversation = OLD.grn;
    ELSIF NEW.state = 'ended' THEN
        DELETE FROM org_chat_settings WHERE conversation = NEW.grn;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER chat_settings_of_registration_end
    AFTER DELETE OR UPDATE OF state ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION chat_settings_of_registration_end();

CREATE FUNCTION chat_settings_of_personal_bot_end() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    DELETE FROM org_chat_settings WHERE conversation = OLD.grn;
    RETURN NULL;
END
$$;

CREATE TRIGGER chat_settings_of_personal_bot_end
    AFTER DELETE ON personal_bots
    FOR EACH ROW EXECUTE FUNCTION chat_settings_of_personal_bot_end();
