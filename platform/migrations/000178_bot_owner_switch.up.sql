-- A person's own bots, outside any organization (ADR-0362 decision 1,
-- ADR-0368): `grn:root/iam/bot/<id>`, the identifier drawn by garam and
-- never given to another bot. The owner is a column, not part of the
-- GRN, and deleting the person deletes their bots. switched_off_at is
-- the bot's switch (decision 9): set, every exchange for it is refused.
CREATE TABLE personal_bots (
    grn             text PRIMARY KEY CHECK (grn LIKE 'grn:root/iam/bot/%'),
    owner_grn       text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    name            text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 128),
    created_at      timestamptz NOT NULL DEFAULT now(),
    switched_off_at timestamptz
);
CREATE INDEX personal_bots_owner ON personal_bots (owner_grn, created_at);

-- The switch of an organization's bot, declared on a cluster or a
-- personal bot registered with it: a row is a bot switched off, by its
-- GRN, whatever its kind. Deleting the organization deletes its rows.
CREATE TABLE bot_switch_offs (
    bot_grn         text PRIMARY KEY CHECK (bot_grn LIKE 'grn:%/iam/bot/%'),
    org_grn         text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    switched_off_at timestamptz NOT NULL DEFAULT now()
);

-- A switch belongs to the bot it was set on, so it goes when the bot
-- does: a bot declared again under an identifier that a tombstone freed
-- must not start switched off. A declaration is gone when it is
-- tombstoned or deleted, a registration when it ends or is deleted.
CREATE FUNCTION bot_switch_off_clear_declaration() RETURNS trigger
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
        DELETE FROM bot_switch_offs WHERE bot_grn =
            'grn:' || split_part(split_part(v_row.instance_grn, '/', 1), ':', 2) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_switch_off_clear_declaration
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_switch_off_clear_declaration();

CREATE FUNCTION bot_switch_off_clear_registration() RETURNS trigger
LANGUAGE plpgsql VOLATILE AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM bot_switch_offs WHERE bot_grn = OLD.grn;
    ELSIF NEW.state = 'ended' THEN
        DELETE FROM bot_switch_offs WHERE bot_grn = NEW.grn;
    END IF;
    RETURN NULL;
END
$$;

CREATE TRIGGER bot_switch_off_clear_registration
    AFTER DELETE OR UPDATE OF state ON registered_bots
    FOR EACH ROW EXECUTE FUNCTION bot_switch_off_clear_registration();

-- A registered bot now reaches the policy service with its owner
-- (ADR-0367 decision 3), which the service reads to refuse a question
-- whose actor is not the subject's bot. A feed that is already on sends
-- each registered bot again; one that is off marks them when it starts.
INSERT INTO policy_outbox (entity_type, entity_id)
SELECT 'Iam::Bot', grn FROM registered_bots
WHERE (SELECT enabled FROM policy_feed)
ON CONFLICT (entity_type, entity_id)
DO UPDATE SET generation = policy_outbox.generation + 1,
    set_aside_code = NULL, set_aside_reason = NULL, set_aside_at = NULL;
