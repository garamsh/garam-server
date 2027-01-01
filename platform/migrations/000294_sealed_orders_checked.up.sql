-- Reads the rows that migration 000293 left unread, beside what is
-- written meanwhile, and says of the orders whose orderer is gone already
-- that they are the maker's.
--
-- What this does to stored rows: sets with_maker on those orders, all of
-- them in plaintext yet.
SET LOCAL lock_timeout = '5s';

UPDATE store_orders SET with_maker = true WHERE maker_org_grn IS NOT NULL AND key_version = 0 AND orderer_is_gone(placed_by_grn);

ALTER TABLE store_orders VALIDATE CONSTRAINT store_orders_sealed_check;
ALTER TABLE store_order_messages VALIDATE CONSTRAINT store_order_messages_sealed_check;
ALTER TABLE product_items VALIDATE CONSTRAINT product_items_sealed_check;
