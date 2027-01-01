-- What is sealed cannot be read without its columns, so this applies
-- only while no row is: `garam cowork unseal --words` writes the
-- plaintext back first. The tables are held from before the count, so
-- that no server seals a row once it was counted.
SET LOCAL lock_timeout = '5s';

LOCK TABLE product_items, store_orders, store_order_messages IN ACCESS EXCLUSIVE MODE;

DO $$
DECLARE
    t text;
    n bigint;
BEGIN
    FOREACH t IN ARRAY ARRAY['store_orders', 'store_order_messages', 'product_items'] LOOP
        EXECUTE format('SELECT count(*) FROM %I WHERE key_version > 0', t) INTO n;
        IF n > 0 THEN
            RAISE EXCEPTION '% rows of % are sealed; run garam cowork unseal --words before going back', n, t;
        END IF;
    END LOOP;
END
$$;

CREATE OR REPLACE FUNCTION space_key_kept_for_words() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.org_grn IS NULL OR NOT EXISTS (SELECT 1 FROM orgs WHERE grn = OLD.org_grn) THEN
        RETURN OLD;
    END IF;
    IF EXISTS (SELECT 1 FROM registered_bots WHERE org_grn = OLD.org_grn AND key_version = OLD.version)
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

CREATE OR REPLACE FUNCTION keep_orders_of_deleted_org() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM store_orders o WHERE o.maker_org_grn = OLD.grn AND order_is_makers_own(OLD.grn, o.for_kind, o.for_grn);
    UPDATE store_orders SET maker_org_grn = NULL, deleted_maker = grn_id(OLD.grn) WHERE maker_org_grn = OLD.grn;
    RETURN OLD;
END;
$$;

DROP INDEX store_orders_key_owner_idx;
DROP FUNCTION orderer_is_gone(text);
DROP FUNCTION order_key_owner(text, text, boolean);

ALTER TABLE product_items
    DROP CONSTRAINT product_items_sealed_check,
    DROP COLUMN content_sealed,
    DROP COLUMN key_version;
ALTER TABLE store_order_messages
    DROP CONSTRAINT store_order_messages_sealed_check,
    DROP COLUMN body_sealed,
    DROP COLUMN key_version,
    ADD CONSTRAINT store_order_messages_body_check CHECK (char_length(body) BETWEEN 1 AND 10000);
ALTER TABLE store_orders
    DROP CONSTRAINT store_orders_sealed_check,
    DROP COLUMN request_sealed,
    DROP COLUMN result_sealed,
    DROP COLUMN key_version,
    DROP COLUMN with_maker;
