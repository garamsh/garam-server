SET LOCAL lock_timeout = '5s';

DROP TRIGGER sessions_sign_out_remote_devices ON sessions;
DROP FUNCTION remote_devices_signed_out();
DROP TABLE remote_claims;
ALTER TABLE sessions DROP COLUMN authenticated_at;
