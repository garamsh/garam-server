SET LOCAL lock_timeout = '5s';

-- The head of a list first, as a write takes them.
LOCK TABLE remote_lists, remote_envelopes, remote_devices IN SHARE ROW EXCLUSIVE MODE;

DROP TRIGGER remote_devices_forget_reader ON remote_devices;
DROP FUNCTION remote_forget_reader();
DROP TABLE remote_reader_tokens;
ALTER TABLE remote_envelopes DROP COLUMN woken_at;
