SET LOCAL lock_timeout = '5s';

LOCK TABLE remote_lists, remote_leavings, remote_devices IN ACCESS EXCLUSIVE MODE;

DROP TRIGGER remote_devices_forget_push ON remote_devices;
DROP TRIGGER remote_leavings_forget_push ON remote_leavings;
DROP TABLE remote_push_tokens;
DROP FUNCTION remote_forget_push();
