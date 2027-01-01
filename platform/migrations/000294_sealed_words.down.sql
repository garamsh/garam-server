-- What is sealed cannot be read without its columns, so this applies
-- only while no row is: `garam cowork unseal --words` writes the
-- plaintext back first. The tables are held from before the count, so
-- that no server seals a row once it was counted.
SET LOCAL lock_timeout = '5s';

LOCK TABLE bot_seat_terms, registered_bots, bot_declarations, bot_declaration_changes, store_order_messages
    IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    FOREACH t IN ARRAY ARRAY['bot_seat_terms', 'registered_bots', 'bot_declarations', 'bot_declaration_changes', 'store_order_messages'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION '% rows of % are sealed; run garam cowork unseal --words before going back', n, t;
        END IF;
    END LOOP;
END
$$;

DROP TRIGGER space_key_kept_for_words ON cowork_space_keys;
DROP FUNCTION space_key_kept_for_words();

CREATE OR REPLACE FUNCTION bot_seat_of_registration(p_bot text)
 RETURNS void
 LANGUAGE plpgsql
AS $function$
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
$function$;

CREATE OR REPLACE FUNCTION bot_seat_follow()
 RETURNS trigger
 LANGUAGE plpgsql
AS $function$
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
$function$;

CREATE OR REPLACE FUNCTION keep_orders_of_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM store_orders o WHERE o.maker_org_grn = OLD.grn AND order_is_makers_own(OLD.grn, o.for_kind, o.for_grn);
    UPDATE store_orders SET maker_org_grn = NULL, deleted_maker = grn_id(OLD.grn) WHERE maker_org_grn = OLD.grn;
    RETURN OLD;
END;
$$;

ALTER TABLE store_order_messages
    DROP CONSTRAINT store_order_messages_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    DROP COLUMN with_maker,
    ADD CONSTRAINT store_order_messages_body_check CHECK (char_length(body) BETWEEN 1 AND 10000);
ALTER TABLE bot_declaration_changes
    DROP CONSTRAINT bot_declaration_changes_sealed_check,
    DROP COLUMN object_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT bot_declaration_changes_object CHECK ((object IS NULL) = (op = 'delete'));
DROP TRIGGER bot_declarations_not_while_deleted ON bot_declarations;
CREATE TRIGGER bot_declarations_not_while_deleted BEFORE INSERT OR UPDATE ON bot_declarations
    FOR EACH ROW WHEN (NOT NEW.tombstoned) EXECUTE FUNCTION refuse_declaring_for_a_deleted_org();
ALTER TABLE bot_declarations
    DROP CONSTRAINT bot_declarations_sealed_check,
    DROP COLUMN object_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT bot_declarations_object CHECK ((object IS NULL) = tombstoned);
ALTER TABLE registered_bots
    DROP CONSTRAINT registered_bots_sealed_check,
    DROP COLUMN soul_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT registered_bots_soul_check CHECK (char_length(soul) BETWEEN 1 AND 65536);
ALTER TABLE bot_seat_terms
    DROP CONSTRAINT bot_seat_terms_sealed_check,
    DROP COLUMN instructions_sealed,
    DROP COLUMN sealed_for,
    DROP COLUMN key_version,
    ADD CONSTRAINT bot_seat_terms_instructions_check CHECK (char_length(instructions) BETWEEN 1 AND 65536);
