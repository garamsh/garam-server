-- The words of an order are kept sealed, as what bots are told is since
-- migration 000279 (ADR-0479 decision 14, ADR-0480): its messages, what
-- it asks for, its result, and the text of the item that carries it on
-- the maker's board. A row holds the plaintext or the sealed value, and
-- its key version says which: 0 is plaintext.
--
-- - An order and its messages are under one space key, which
--   order_key_owner names: that of the person who placed it, or of the
--   organization of the bot that did. Once that account or organization
--   is gone, with its key, with_maker is set and they are under the
--   maker's.
-- - An order nobody is left to read, its maker deleted and who placed it
--   gone, is deleted.
-- - An item is under the key of its product's organization.
--
-- What this does to stored rows: nothing. Each keeps its text and is at
-- version 0, which is a default the tables are not written again for. The
-- checks are NOT VALID, so no row is read while the tables are held, and
-- migration 000291 reads them and sets with_maker where who placed an
-- order is gone.
SET LOCAL lock_timeout = '5s';

-- The tables are taken in the order that an order is placed and delivered in.
ALTER TABLE product_items
    ADD COLUMN content_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT product_items_sealed_check CHECK (
        key_version = 0 AND content_sealed IS NULL
        OR key_version > 0 AND content = '' AND content_sealed IS NOT NULL AND octet_length(content_sealed) >= 33
            AND substring(content_sealed FOR 5) = '\x01'::bytea || int4send(key_version)) NOT VALID;

ALTER TABLE store_orders
    ADD COLUMN request_sealed bytea,
    ADD COLUMN result_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD COLUMN with_maker boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT store_orders_sealed_check CHECK (
        key_version = 0 AND request_sealed IS NULL AND result_sealed IS NULL
        OR key_version > 0 AND request = '' AND result = ''
            AND request_sealed IS NOT NULL AND octet_length(request_sealed) >= 33
            AND substring(request_sealed FOR 5) = '\x01'::bytea || int4send(key_version)
            AND result_sealed IS NOT NULL AND octet_length(result_sealed) >= 33
            AND substring(result_sealed FOR 5) = '\x01'::bytea || int4send(key_version)) NOT VALID;

ALTER TABLE store_order_messages
    DROP CONSTRAINT store_order_messages_body_check,
    ADD COLUMN body_sealed bytea,
    ADD COLUMN key_version integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT store_order_messages_sealed_check CHECK (
        key_version = 0 AND body_sealed IS NULL AND char_length(body) BETWEEN 1 AND 10000
        OR key_version > 0 AND body = '' AND body_sealed IS NOT NULL AND octet_length(body_sealed) >= 34
            AND substring(body_sealed FOR 5) = '\x01'::bytea || int4send(key_version)) NOT VALID;

-- Whose space key an order's words are under.
CREATE FUNCTION order_key_owner(placed_by text, maker text, with_maker boolean) RETURNS text
LANGUAGE sql IMMUTABLE
RETURN CASE WHEN with_maker THEN maker
    WHEN grn_type(placed_by) = 'user' THEN placed_by
    ELSE 'grn:root/iam/org/' || grn_org(placed_by) END;

-- For the orders a deletion holds, the moving of a key's rows and the
-- trigger below, all of which name the owner.
CREATE INDEX store_orders_key_owner_idx ON store_orders (order_key_owner(placed_by_grn, maker_org_grn, with_maker));

-- Whether who placed an order is gone: the person's account, or the
-- organization of the bot.
CREATE FUNCTION orderer_is_gone(placed_by text) RETURNS boolean
LANGUAGE sql STABLE
RETURN NOT EXISTS (SELECT 1 FROM users WHERE grn = order_key_owner(placed_by, NULL, false))
    AND NOT EXISTS (SELECT 1 FROM orgs WHERE grn = order_key_owner(placed_by, NULL, false));

-- The orders are held in one order, the same as the erasing of an account
-- holds them in, so that neither waits for the other with some in hand.
CREATE OR REPLACE FUNCTION keep_orders_of_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM 1 FROM store_orders WHERE maker_org_grn = OLD.grn ORDER BY id FOR UPDATE;
    DELETE FROM store_orders o WHERE o.maker_org_grn = OLD.grn
        AND (order_is_makers_own(OLD.grn, o.for_kind, o.for_grn)
            OR o.with_maker OR orderer_is_gone(o.placed_by_grn)
            OR order_key_owner(o.placed_by_grn, NULL, false) = OLD.grn);
    UPDATE store_orders SET maker_org_grn = NULL, deleted_maker = grn_id(OLD.grn) WHERE maker_org_grn = OLD.grn;
    RETURN OLD;
END;
$$;

-- As in migration 000279, with the orders and the items.
CREATE OR REPLACE FUNCTION space_key_kept_for_words() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_owner text := coalesce(OLD.user_grn, OLD.org_grn);
BEGIN
    IF NOT EXISTS (SELECT 1 FROM users WHERE grn = OLD.user_grn) AND NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        RETURN OLD;
    END IF;
    IF EXISTS (SELECT 1 FROM store_orders o
            WHERE order_key_owner(o.placed_by_grn, o.maker_org_grn, o.with_maker) = v_owner AND o.key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM store_order_messages m JOIN store_orders o ON o.id = m.order_id
            WHERE order_key_owner(o.placed_by_grn, o.maker_org_grn, o.with_maker) = v_owner AND m.key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM product_items i JOIN products p ON p.id = i.product_id
            WHERE p.org_grn = OLD.org_grn AND i.key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM registered_bots WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM bot_seat_terms t JOIN bot_seats s ON s.grn = t.seat_grn
            WHERE s.org_grn = OLD.org_grn AND t.key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM bot_declarations d JOIN instances i ON i.grn = d.instance_grn
            WHERE i.org_grn = OLD.org_grn AND d.key_version = OLD.version)
        OR EXISTS (SELECT 1 FROM bot_declaration_changes c JOIN instances i ON i.grn = c.instance_grn
            WHERE i.org_grn = OLD.org_grn AND c.key_version = OLD.version)
    THEN
        RETURN NULL;
    END IF;
    RETURN OLD;
END
$$;
