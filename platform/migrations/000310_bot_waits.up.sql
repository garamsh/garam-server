-- The waits of clusters' bots (garam ADR-0481 decision 14): a time at
-- which a bot goes on once with what it is at.
--
-- What this adds:
--   bot_waits: one row a wait, whose words are sealed. It is of the run
--       that made it, whose conversation, askers, mark and depth the run
--       it begins takes over. turn_id is the turn it began, which it is
--       over with.
--   bot_chat_turns: a turn of a wait answers the message of the turn it
--       was made in, so a message may have a turn of its own and those.
--
-- What this does to stored rows: nothing.
--
-- The table it changes and those it refers to are locked first, in the
-- order in which a write to them locks them: what is not had in 5
-- seconds is given up, all of it, and asked for again, 12 times in all,
-- as migration 000276 does.
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    FOR v_try IN 1..12 LOOP
        BEGIN
            LOCK TABLE orgs, bot_declarations, org_messages IN SHARE ROW EXCLUSIVE MODE;
            LOCK TABLE bot_chat_turns IN ACCESS EXCLUSIVE MODE;
            LOCK TABLE bot_runs, cowork_space_keys IN SHARE ROW EXCLUSIVE MODE;
            RETURN;
        EXCEPTION WHEN lock_not_available THEN
            IF v_try = 12 THEN
                RAISE;
            END IF;
        END;
        PERFORM pg_sleep(1);
    END LOOP;
END
$$;

CREATE TABLE bot_waits (
    id          uuid PRIMARY KEY,
    org_grn     text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn     text NOT NULL,
    run_id      uuid NOT NULL REFERENCES bot_runs (id) ON DELETE CASCADE,
    -- The message of the chat it was made in, with which it goes, and
    -- NULL for one of given work.
    message_id  uuid REFERENCES org_messages (id) ON DELETE CASCADE,
    at          timestamptz NOT NULL,
    words       bytea NOT NULL,
    key_version integer NOT NULL CHECK (key_version >= 1),
    created_at  timestamptz NOT NULL DEFAULT now(),
    turn_id     uuid UNIQUE REFERENCES bot_chat_turns (id) ON DELETE CASCADE,
    CONSTRAINT bot_waits_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT bot_waits_sealed_check CHECK (
        octet_length(words) >= 33 AND substring(words FOR 5) = '\x01'::bytea || int4send(key_version))
);
CREATE INDEX bot_waits_of_bot ON bot_waits (bot_grn, at) WHERE turn_id IS NULL;
CREATE INDEX bot_waits_of_run ON bot_waits (run_id);
CREATE INDEX bot_waits_of_message ON bot_waits (message_id) WHERE message_id IS NOT NULL;

CREATE TRIGGER bot_waits_not_while_deleted BEFORE INSERT ON bot_waits
    FOR EACH ROW EXECUTE FUNCTION refuse_joining_a_deleted_org();

-- A wait goes with the declaration of its bot, as an automation does.
CREATE FUNCTION bot_waits_clear_declaration() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM bot_waits WHERE bot_grn = 'grn:' || grn_org(v_row.instance_grn) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_waits_clear_declaration
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_waits_clear_declaration();

ALTER TABLE bot_chat_turns DROP CONSTRAINT bot_chat_turns_message_id_key;
CREATE UNIQUE INDEX bot_chat_turns_one_of_message ON bot_chat_turns (message_id) WHERE kind <> 'wait';
CREATE INDEX bot_chat_turns_of_message ON bot_chat_turns (message_id);
