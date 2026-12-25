SET LOCAL lock_timeout = '5s';
ALTER TABLE sign_up_attempts DROP COLUMN network;
ALTER TABLE password_attempts DROP COLUMN client, DROP COLUMN network, DROP COLUMN holder, DROP COLUMN name;
