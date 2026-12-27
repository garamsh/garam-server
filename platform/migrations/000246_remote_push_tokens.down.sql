SET LOCAL lock_timeout = '5s';

DROP TRIGGER remote_devices_forget_push ON remote_devices;
DROP TABLE remote_push_tokens;
DROP FUNCTION remote_forget_push();
