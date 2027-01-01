-- Reads the rows that migration 000294 left unread, beside what is
-- written meanwhile.
--
-- What this does to stored rows: nothing.
SET LOCAL lock_timeout = '5s';

ALTER TABLE bot_seat_terms VALIDATE CONSTRAINT bot_seat_terms_sealed_check;
ALTER TABLE registered_bots VALIDATE CONSTRAINT registered_bots_sealed_check;
ALTER TABLE bot_declarations VALIDATE CONSTRAINT bot_declarations_sealed_check;
ALTER TABLE bot_declaration_changes VALIDATE CONSTRAINT bot_declaration_changes_sealed_check;
ALTER TABLE store_order_messages VALIDATE CONSTRAINT store_order_messages_sealed_check;
