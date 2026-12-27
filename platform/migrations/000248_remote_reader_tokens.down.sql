SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE FUNCTION remote_forget_push() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM remote_push_tokens WHERE owner_grn = NEW.owner_grn AND device_id = NEW.device_id;
    RETURN NULL;
END $$;

DROP TABLE remote_reader_tokens;
ALTER TABLE remote_envelopes DROP COLUMN woken_at;
