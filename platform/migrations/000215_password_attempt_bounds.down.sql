SET LOCAL lock_timeout = '5s';
ALTER TABLE password_attempts DROP COLUMN client, DROP COLUMN holder, DROP COLUMN name;
