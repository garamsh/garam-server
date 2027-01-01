-- The automations of clusters' bots (garam ADR-0481 decision 13,
-- ADR-0475 decision 13): work a person has a bot do at set times.
--
-- What this adds:
--   bot_automations: one row an automation, whose words are sealed.
--   bot_chat_cards.automation_id: the automation a card shows.
--   Triggers that delete a bot's rows as its declaration goes, and take
--   back the card of one that waits for its maker no more.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

CREATE TABLE bot_automations (
    id           uuid PRIMARY KEY,
    org_grn      text NOT NULL REFERENCES orgs (grn) ON DELETE CASCADE,
    bot_grn      text NOT NULL,
    maker_grn    text NOT NULL REFERENCES users (grn) ON DELETE CASCADE,
    -- When it is due: every interval_n minutes or hours, or at at_time of
    -- time_zone each day or on days of each week, 0 being a Sunday.
    every        text NOT NULL,
    interval_n   integer,
    at_time      text,
    days         smallint[],
    time_zone    text,
    switched_on  boolean NOT NULL,
    -- Why garam has it off, and nothing where a person turned it off.
    off_because  text,
    due_at       timestamptz,
    ran_at       timestamptz,
    -- What the bot is told and what it may use, for its maker alone.
    words        bytea NOT NULL,
    key_version  integer NOT NULL CHECK (key_version >= 1),
    version      integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    -- The run in which the bot made or changed it, until its maker turns
    -- it on, and whether it made it there.
    drafted_in   uuid,
    drafted_new  boolean NOT NULL DEFAULT false,
    CONSTRAINT bot_automations_space_key_fkey FOREIGN KEY (org_grn, key_version) REFERENCES cowork_space_keys (owner_grn, version),
    CONSTRAINT bot_automations_sealed_check CHECK (
        octet_length(words) >= 33 AND substring(words FOR 5) = '\x01'::bytea || int4send(key_version)),
    CONSTRAINT bot_automations_schedule_check CHECK (CASE
        WHEN every = 'minutes' THEN interval_n IS NOT NULL AND interval_n BETWEEN 5 AND 999 AND num_nonnulls(at_time, days, time_zone) = 0
        WHEN every = 'hours' THEN interval_n IS NOT NULL AND interval_n BETWEEN 1 AND 999 AND num_nonnulls(at_time, days, time_zone) = 0
        WHEN every = 'day' THEN num_nonnulls(at_time, time_zone) = 2 AND num_nonnulls(interval_n, days) = 0
        WHEN every = 'week' THEN num_nonnulls(at_time, time_zone, days) = 3 AND interval_n IS NULL AND cardinality(days) BETWEEN 1 AND 7
        ELSE false END),
    CONSTRAINT bot_automations_off_because_check CHECK (
        off_because IN ('maker_left', 'maker_suspended', 'maker_may_not', 'subscription', 'not_shown')),
    CONSTRAINT bot_automations_on_check CHECK (
        switched_on = (due_at IS NOT NULL) AND NOT (switched_on AND num_nonnulls(off_because, drafted_in) > 0)),
    CONSTRAINT bot_automations_drafted_check CHECK (NOT drafted_new OR drafted_in IS NOT NULL)
);
CREATE INDEX bot_automations_of_bot ON bot_automations (org_grn, bot_grn, created_at DESC, id DESC);
CREATE INDEX bot_automations_of_maker ON bot_automations (maker_grn);
CREATE INDEX bot_automations_due ON bot_automations (due_at) WHERE switched_on;

-- Whose it is never changes, which its words are sealed to.
CREATE FUNCTION bot_automations_stay_whose() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF (NEW.id, NEW.org_grn, NEW.bot_grn, NEW.maker_grn, NEW.created_at)
        IS DISTINCT FROM (OLD.id, OLD.org_grn, OLD.bot_grn, OLD.maker_grn, OLD.created_at) THEN
        RAISE EXCEPTION 'bot_automations: an automation stays its maker''s and its bot''s';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER bot_automations_stay_whose BEFORE UPDATE ON bot_automations
    FOR EACH ROW EXECUTE FUNCTION bot_automations_stay_whose();

CREATE TRIGGER bot_automations_not_while_deleted BEFORE INSERT ON bot_automations
    FOR EACH ROW EXECUTE FUNCTION refuse_joining_a_deleted_org();

-- An automation goes with the declaration of its bot, as the switch of
-- its work does.
CREATE FUNCTION bot_automations_clear_declaration() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
DECLARE
    v_row bot_declarations;
BEGIN
    IF TG_OP = 'DELETE' THEN
        v_row := OLD;
    ELSE
        v_row := NEW;
    END IF;
    IF v_row.kind = 'Bot' AND (TG_OP = 'DELETE' OR v_row.tombstoned) THEN
        DELETE FROM bot_automations
        WHERE bot_grn = 'grn:' || grn_org(v_row.instance_grn) || '/iam/bot/' || v_row.id;
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_automations_clear_declaration
    AFTER DELETE OR UPDATE OF tombstoned ON bot_declarations
    FOR EACH ROW EXECUTE FUNCTION bot_automations_clear_declaration();

ALTER TABLE bot_chat_cards ADD COLUMN automation_id uuid;
CREATE INDEX bot_chat_cards_automation_idx ON bot_chat_cards (automation_id) WHERE automation_id IS NOT NULL AND state = 'open';

-- The card of an automation that its maker turned on, or that is gone,
-- is taken back with it. The press of the card keeps its answer after.
CREATE FUNCTION bot_automations_take_card_back() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.drafted_in IS NULL THEN
        UPDATE bot_chat_cards SET state = 'withdrawn' WHERE automation_id = OLD.id AND state = 'open';
    END IF;
    RETURN NULL;
END
$$;
CREATE TRIGGER bot_automations_take_card_back
    AFTER DELETE OR UPDATE OF drafted_in ON bot_automations
    FOR EACH ROW WHEN (OLD.drafted_in IS NOT NULL) EXECUTE FUNCTION bot_automations_take_card_back();
